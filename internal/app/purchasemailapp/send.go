package purchasemailapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// errRetryLater: Resend o Tiendanube pidieron esperar (429). El mail seguro
// no salió, el pedido volvió a la fila y la pasada se corta.
var errRetryLater = errors.New("Resend o Tiendanube pidieron esperar")

// RunResult cuenta lo que pasó en una pasada.
type RunResult struct {
	Off        bool // no hay plantilla activa
	Sent       int
	Uncertain  int
	Skipped    int
	Failed     int
	CapReached bool // quedaron pedidos para mañana
	Stopped    bool // Franco apagó o cambió la plantilla durante la pasada
	RetryLater bool // un 429 cortó la pasada; sigue en la próxima
}

// Run es una pasada del trabajo fijo: lee los pedidos pagados de los
// últimos días y le manda el mail a cada uno que todavía no lo tuvo.
func (s *Service) Run(ctx context.Context) (RunResult, error) {
	t, ok, err := s.d.Store.ActivePurchaseTemplate(ctx)
	if err != nil || !ok {
		return RunResult{Off: !ok}, err
	}
	if t.ApprovedAt == nil {
		return RunResult{}, fmt.Errorf("la plantilla activa %d no tiene fecha de aprobación", t.ID)
	}
	orders, err := s.d.Orders.ListPaidOrders(ctx, s.now().AddDate(0, 0, -purchasemail.LookbackDays))
	if err != nil {
		return RunResult{}, err
	}
	sort.SliceStable(orders, func(i, j int) bool { return orders[i].PaidAt.Before(orders[j].PaidAt) })
	attempts, err := s.d.Store.CountPurchaseAttemptsSince(ctx, s.startOfDay())
	if err != nil {
		return RunResult{}, err
	}
	var res RunResult
	for _, o := range orders {
		if !o.Eligible(*t.ApprovedAt) {
			continue
		}
		if attempts >= s.cfg.DailyCap {
			res.CapReached = true
			break
		}
		// Franco puede apagarla o reemplazarla mientras corre la pasada.
		if still, err := s.stillActive(ctx, t.ID); err != nil || !still {
			res.Stopped = !still
			return res, err
		}
		status, err := s.handle(ctx, o, t)
		if errors.Is(err, errRetryLater) {
			res.RetryLater = true
			return res, nil
		}
		if err != nil {
			return res, err
		}
		res.count(status)
		if status == purchasemail.StatusSent || status == purchasemail.StatusUncertain {
			attempts++
		}
	}
	return res, nil
}

func (s *Service) stillActive(ctx context.Context, id int64) (bool, error) {
	t, ok, err := s.d.Store.ActivePurchaseTemplate(ctx)
	return ok && t.ID == id, err
}

// handle toma el pedido y le manda el mail; "" si el pedido ya tenía uno.
func (s *Service) handle(ctx context.Context, o purchasemail.Order, t purchasemail.Template) (purchasemail.Status, error) {
	m := purchasemail.NewMail(o, t, s.now())
	reason := m.SkipReason(o)
	if reason == "" {
		out, err := s.d.Unsubs.IsUnsubscribed(ctx, m.To)
		if err != nil {
			return "", err
		}
		if out {
			reason = "la persona se dio de baja"
		}
	}
	if reason != "" {
		m = m.WithStatus(purchasemail.StatusSkipped, reason)
	}
	claimed, ok, err := s.d.Store.ClaimPurchaseMail(ctx, m)
	if err != nil || !ok {
		return "", err
	}
	if claimed.Status == purchasemail.StatusSkipped {
		return purchasemail.StatusSkipped, nil
	}
	done, err := s.send(ctx, claimed, t)
	return done.Status, err
}

// send crea el cupón, lo guarda y manda el mail. Cada salida queda guardada.
// Lo que se guarda usa un contexto que no se corta: un deploy en el medio no
// deja el mail sin estado.
func (s *Service) send(ctx context.Context, m purchasemail.Mail, t purchasemail.Template) (purchasemail.Mail, error) {
	keep := context.WithoutCancel(ctx)
	withCoupon, err := s.issueCoupon(ctx, m)
	if domain.KindOf(err) == domain.KindRateLimited {
		return m, s.release(keep, m)
	}
	if err != nil {
		return s.finish(keep, m.WithStatus(purchasemail.StatusFailed, err.Error()))
	}
	// El cupón queda guardado antes de mandar: si el proceso se corta, se sabe cuál es.
	if err := s.d.Store.UpdatePurchaseMail(keep, withCoupon, purchasemail.StatusSending); err != nil {
		return s.finish(keep, m.WithStatus(purchasemail.StatusFailed, "no se pudo guardar el cupón: "+err.Error()+s.dropCoupon(keep, withCoupon)))
	}
	m = withCoupon
	// La baja se vuelve a mirar justo antes de mandar.
	if out, err := s.d.Unsubs.IsUnsubscribed(ctx, m.To); err != nil || out {
		reason := "la persona se dio de baja"
		if err != nil {
			reason = "no se pudo revisar la baja: " + err.Error()
		}
		return s.finish(keep, m.WithStatus(purchasemail.StatusSkipped, reason+s.dropCoupon(keep, m)))
	}
	msg, err := s.Render(m, t)
	if err != nil {
		return s.finish(keep, m.WithStatus(purchasemail.StatusFailed, err.Error()+s.dropCoupon(keep, m)))
	}
	providerID, err := s.d.Mailer.Send(ctx, ports.OutgoingMail{
		To: m.To, Subject: t.Subject, Text: msg.Text, HTML: msg.HTML,
		UnsubscribeURL: s.d.Links.PurchaseUnsubscribe(m.ID), IdempotencyKey: "purchase-mail-" + strconv.FormatInt(m.ID, 10),
	})
	return s.afterSend(keep, m, providerID, err)
}

// afterSend guarda lo que contestó Resend.
func (s *Service) afterSend(ctx context.Context, m purchasemail.Mail, providerID string, err error) (purchasemail.Mail, error) {
	switch {
	case errors.Is(err, recovery.ErrMailRateLimited):
		if drop := s.dropCoupon(ctx, m); drop != "" {
			// Sin poder borrar el cupón no se libera: quedaría otro cupón al reintentar.
			return s.finish(ctx, m.WithStatus(purchasemail.StatusFailed, err.Error()+drop))
		}
		return m, s.release(ctx, m)
	case errors.Is(err, recovery.ErrMailRejected):
		return s.finish(ctx, m.WithStatus(purchasemail.StatusFailed, err.Error()+s.dropCoupon(ctx, m)))
	case err != nil:
		return s.finish(ctx, m.WithStatus(purchasemail.StatusUncertain, err.Error()))
	}
	sent := m.WithStatus(purchasemail.StatusSent, "")
	at := s.now()
	sent.SentAt, sent.ProviderID = &at, providerID
	return s.finish(ctx, sent)
}

// release devuelve el pedido a la fila (el mail seguro no salió) y corta la
// pasada con errRetryLater.
func (s *Service) release(ctx context.Context, m purchasemail.Mail) error {
	if err := s.d.Store.ReleasePurchaseMail(ctx, m.ID); err != nil {
		_, ferr := s.finish(ctx, m.WithStatus(purchasemail.StatusFailed, "pidieron esperar y no se pudo liberar el pedido: "+err.Error()))
		return errors.Join(err, ferr)
	}
	return errRetryLater
}

// issueCoupon crea el cupón único en Tiendanube. Prueba los códigos en orden
// y pasa al siguiente sólo si Tiendanube rechaza el código.
func (s *Service) issueCoupon(ctx context.Context, m purchasemail.Mail) (purchasemail.Mail, error) {
	from := s.couponFrom(m) // la misma fecha que muestra el mail
	var rejected error
	for _, code := range m.CouponCodes() {
		id, err := s.d.Coupons.CreateCoupon(ctx, purchasemail.NewCoupon(code, from))
		switch {
		case errors.Is(err, recovery.ErrCouponCodeRejected):
			rejected = err
			continue
		case domain.KindOf(err) == domain.KindRateLimited:
			return m, err // seguro no se creó: se reintenta en la próxima pasada
		case domain.KindOf(err) == domain.KindUpstream:
			return m, fmt.Errorf("Tiendanube no confirmó el cupón %s: %w. Fijate en Tiendanube si quedó el cupón %s y borralo", code, err, code)
		case err != nil:
			return m, fmt.Errorf("Tiendanube no creó el cupón %s: %w", code, err)
		}
		m.CouponID, m.CouponCode = id, code
		return m, nil
	}
	return m, fmt.Errorf("Tiendanube no aceptó ningún código de cupón: %w", rejected)
}

// dropCoupon borra el cupón de un mail que no salió. Devuelve el texto a
// sumar al detalle si no se pudo, para borrarlo a mano.
func (s *Service) dropCoupon(ctx context.Context, m purchasemail.Mail) string {
	if m.CouponID == 0 {
		return ""
	}
	if err := s.d.Coupons.DeleteCoupon(ctx, m.CouponID); err != nil && domain.KindOf(err) != domain.KindNotFound {
		return fmt.Sprintf(" (y no se pudo borrar el cupón %s: borralo a mano en Tiendanube: %v)", m.CouponCode, err)
	}
	return ""
}

// finish guarda el estado final, que sale de "sending".
func (s *Service) finish(ctx context.Context, m purchasemail.Mail) (purchasemail.Mail, error) {
	if err := s.d.Store.UpdatePurchaseMail(ctx, m, purchasemail.StatusSending); err != nil {
		return m, fmt.Errorf("el mail post compra %d quedó %s pero no se pudo guardar: %w", m.ID, m.Status, err)
	}
	return m, nil
}

func (r *RunResult) count(s purchasemail.Status) {
	switch s {
	case purchasemail.StatusSent:
		r.Sent++
	case purchasemail.StatusUncertain:
		r.Uncertain++
	case purchasemail.StatusSkipped:
		r.Skipped++
	case purchasemail.StatusFailed:
		r.Failed++
	}
}

// Every corre una pasada ahora y después cada interval, hasta que ctx termine.
func (s *Service) Every(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		s.runAndLog(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) runAndLog(ctx context.Context) {
	res, err := s.Run(ctx)
	switch {
	case err != nil:
		slog.Error("mail post compra: la pasada falló", "error", err)
	case res.Off:
		slog.Debug("mail post compra: apagado (no hay plantilla aprobada)")
	case res.Stopped:
		slog.Info("mail post compra: la plantilla se apagó o cambió durante la pasada; se cortó", "enviados", res.Sent)
	case res.RetryLater:
		slog.Warn("mail post compra: Resend o Tiendanube pidieron esperar; sigue en la próxima pasada", "enviados", res.Sent)
	case res.CapReached:
		slog.Warn("mail post compra: se llegó al tope diario; el resto sale mañana", "enviados", res.Sent, "tope", s.cfg.DailyCap)
	case res.Sent+res.Uncertain+res.Skipped+res.Failed > 0:
		slog.Info("mail post compra: pasada", "enviados", res.Sent, "en_duda", res.Uncertain, "omitidos", res.Skipped, "fallidos", res.Failed)
	}
}
