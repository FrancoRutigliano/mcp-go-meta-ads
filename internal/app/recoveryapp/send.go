package recoveryapp

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// unsubscribeFooter va al final de cada mail.
const unsubscribeFooter = "\n\n--\nSi no querés recibir más mails de Más Hats, date de baja acá: "

// Approve verifica el código de Franco y manda el mail. El estado y el tope se
// revisan antes de verificar, para no gastar un código en un mail que no va a
// salir. Lo que pasó queda guardado en el mail devuelto.
func (s *Service) Approve(ctx context.Context, id int64, proof string) (recovery.Email, error) {
	const op = "recoveryapp.Approve"
	e, err := s.store.GetRecoveryEmail(ctx, id)
	if err != nil {
		return recovery.Email{}, err
	}
	if e.Status != recovery.StatusPending {
		return e, invalid(op, recovery.ErrNotPending)
	}
	if e.Expired(s.now()) {
		_ = s.store.UpdateRecoveryEmail(ctx, e.WithStatus(recovery.StatusExpired, "nadie lo aprobó en 48 horas"), recovery.StatusPending)
		return e, invalid(op, recovery.ErrApprovalExpired)
	}
	if err := s.checkRoom(ctx, op, 1); err != nil {
		return e, err
	}
	identity, err := s.verifier.Verify(ctx, registryapp.ApprovalRequest{
		Action: ActionApproveRecoveryEmail, SubjectID: id, ApprovedBy: "página de aprobación", Proof: proof})
	if err != nil {
		return e, err
	}
	if identity == "" {
		return e, registryapp.ErrApprovalUnverified
	}
	at := s.now()
	e.ApprovedBy, e.ApprovedAt = identity, &at
	// Con el código ya gastado, el envío sigue aunque Franco cierre la página.
	return s.send(context.WithoutCancel(ctx), e)
}

// send reserva el mail (con lugar en el cupo de carritos), vuelve a leer el
// carrito y lo manda. Cada salida queda guardada: enviado, omitido, fallido
// o en duda. Sin lugar el mail sigue pendiente.
func (s *Service) send(ctx context.Context, e recovery.Email) (recovery.Email, error) {
	const op = "recoveryapp.send"
	attempt := s.now()
	e.AttemptedAt = &attempt
	sending := e.WithStatus(recovery.StatusSending, "")
	err := s.store.ClaimRecoveryEmail(ctx, sending, s.quota.Gate(mailquota.KindRecovery, 1))
	switch {
	case errors.Is(err, mailquota.ErrNoRoom):
		return e, invalid(op, fmt.Errorf("%w: %w; sigue pendiente, aprobalo mañana", recovery.ErrDailyCapReached, err))
	case err != nil:
		return e, err // otra aprobación lo tomó primero
	}
	cart, reason, err := s.skipReason(ctx, sending)
	switch {
	case err != nil:
		return s.finish(ctx, sending.WithStatus(recovery.StatusFailed, "no se pudo volver a leer el carrito: "+err.Error()))
	case reason != "":
		return s.finish(ctx, sending.WithStatus(recovery.StatusSkipped, reason))
	}
	if err := sending.CheckCoupon(cart); err != nil {
		return s.finish(ctx, sending.WithStatus(recovery.StatusFailed,
			"el carrito cambió desde la propuesta: "+err.Error()+". Pedile a Duet otro mail"))
	}
	if sending.CouponPercent > 0 {
		withCoupon, err := s.issueCoupon(ctx, sending)
		if err != nil {
			return s.finish(ctx, sending.WithStatus(recovery.StatusFailed, err.Error()))
		}
		// El cupón queda guardado antes de mandar: si el proceso se corta, se sabe cuál es.
		if err := s.store.UpdateRecoveryEmail(ctx, withCoupon, recovery.StatusSending); err != nil {
			return s.finish(ctx, sending.WithStatus(recovery.StatusFailed,
				"no se pudo guardar el cupón: "+err.Error()+s.dropCoupon(ctx, withCoupon)))
		}
		sending = withCoupon
	}
	msg, err := s.Render(sending)
	if err != nil {
		return s.finish(ctx, sending.WithStatus(recovery.StatusFailed, err.Error()+s.dropCoupon(ctx, sending)))
	}
	providerID, err := s.mailer.Send(ctx, ports.OutgoingMail{
		To: sending.To, Subject: sending.Subject, Text: msg.Text, HTML: msg.HTML,
		UnsubscribeURL: s.links.Unsubscribe(sending.ID), IdempotencyKey: "recovery-email-" + strconv.FormatInt(sending.ID, 10),
	})
	switch {
	case errors.Is(err, recovery.ErrMailRejected):
		// Seguro no salió: el cupón no tiene que quedar vivo en el carrito.
		return s.finish(ctx, sending.WithStatus(recovery.StatusFailed, err.Error()+s.dropCoupon(ctx, sending)))
	case err != nil:
		return s.finish(ctx, sending.WithStatus(recovery.StatusUncertain, err.Error()))
	}
	sent := sending.WithStatus(recovery.StatusSent, "")
	sentAt := s.now()
	sent.SentAt, sent.ProviderID = &sentAt, providerID
	return s.finish(ctx, sent)
}

// skipReason vuelve a leer el carrito y dice por qué no hay que mandar el
// mail, o "" si hay que mandarlo.
func (s *Service) skipReason(ctx context.Context, e recovery.Email) (recovery.Checkout, string, error) {
	c, err := s.checkouts.GetCheckout(ctx, e.CheckoutID)
	if err != nil {
		return c, "", err
	}
	switch {
	case c.Completed():
		return c, "el carrito ya se convirtió en compra", nil
	case c.TooOld(s.now()):
		return c, fmt.Sprintf("el carrito pasó los %d días", recovery.MaxAgeDays), nil
	}
	out, err := s.store.IsUnsubscribed(ctx, e.To)
	if err != nil {
		return c, "", err
	}
	if out {
		return c, "la persona se dio de baja", nil
	}
	return c, "", nil
}

// finish guarda el estado final, que sale del estado "sending".
func (s *Service) finish(ctx context.Context, e recovery.Email) (recovery.Email, error) {
	if err := s.store.UpdateRecoveryEmail(ctx, e, recovery.StatusSending); err != nil {
		return e, fmt.Errorf("el mail quedó en estado %s pero no se pudo guardar: %w", e.Status, err)
	}
	return e, nil
}

// checkRoom rechaza, antes de gastar un código, si hoy no entran n mails
// de carrito en el cupo. El que decide es el pedido de lugar de cada envío.
func (s *Service) checkRoom(ctx context.Context, op string, n int) error {
	q, err := s.quota.Kind(ctx, mailquota.KindRecovery)
	if err != nil {
		return fmt.Errorf("leer el cupo de mails de carrito: %w", err)
	}
	free := q.Free
	switch {
	case n > free && n == 1:
		return invalid(op, fmt.Errorf("%w: hoy no queda cupo de mails de carrito, aprobalo mañana", recovery.ErrDailyCapReached))
	case n > free:
		return invalid(op, fmt.Errorf("%w: hoy quedan %d mails de carrito, destildá %d", recovery.ErrDailyCapReached, free, n-free))
	}
	return nil
}

// Unsubscribe da de baja a quien recibió el mail id. No necesita código: la
// pide quien recibió el mail, con el link firmado.
func (s *Service) Unsubscribe(ctx context.Context, emailID int64) (string, error) {
	e, err := s.store.GetRecoveryEmail(ctx, emailID)
	if err != nil {
		return "", err
	}
	if err := s.store.Unsubscribe(ctx, e.To, s.now()); err != nil {
		return "", err
	}
	return e.To, nil
}
