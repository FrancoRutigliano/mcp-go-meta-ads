// Package recoveryapp recupera carritos abandonados por mail: lista los
// carritos, guarda la propuesta de Duet y, sólo con el código de Franco, la
// manda (DECISIONES.md #46).
package recoveryapp

import (
	"context"
	"fmt"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// ActionApproveRecoveryEmail es la acción que verifica el código.
const ActionApproveRecoveryEmail = "approve_recovery_email"

// UnsubscribeLinks arma el link de baja de un mail.
type UnsubscribeLinks interface {
	Unsubscribe(emailID int64) string
}

// Quota es el cupo diario de mails (lo implementa *mailquotaapp.Service):
// cuántos mails de carrito pueden salir hoy y el pedido de lugar de cada uno.
type Quota interface {
	Kind(ctx context.Context, k mailquota.Kind) (mailquota.KindReport, error)
	Gate(k mailquota.Kind, mails int) mailquota.Gate
}

// Config es el aspecto del mail. El tope diario es el cupo de mails de
// carrito (Quota).
type Config struct {
	// LogoURL es el logo de la tienda (https) para el encabezado del mail;
	// sin logo va el nombre.
	LogoURL   string
	StoreName string // "" = Más Hats
}

func (c Config) storeName() string {
	if c.StoreName == "" {
		return defaultStoreName
	}
	return c.StoreName
}

// Service es la recuperación de carritos.
type Service struct {
	checkouts ports.CheckoutGateway
	coupons   ports.CouponGateway
	store     ports.RecoveryStore
	mailer    ports.Mailer
	verifier  registryapp.ApprovalVerifier
	links     UnsubscribeLinks
	quota     Quota
	cfg       Config
	loc       *time.Location
	now       func() time.Time
}

// Deps son las piezas del servicio.
type Deps struct {
	Checkouts ports.CheckoutGateway
	Store     ports.RecoveryStore
	Mailer    ports.Mailer
	Verifier  registryapp.ApprovalVerifier
	Links     UnsubscribeLinks
	Coupons   ports.CouponGateway
	Quota     Quota
}

// New arma el servicio.
func New(d Deps, cfg Config, loc *time.Location, now func() time.Time) *Service {
	return &Service{checkouts: d.Checkouts, coupons: d.Coupons, store: d.Store, mailer: d.Mailer, verifier: d.Verifier,
		links: d.Links, quota: d.Quota, cfg: cfg, loc: loc, now: now}
}

// Abandoned son los carritos a los que se les puede escribir.
type Abandoned struct {
	Days      int
	Summary   recovery.Summary
	Checkouts []recovery.Checkout
}

// ListAbandoned devuelve los carritos de los últimos days días (1 a 30) que
// no se completaron y tienen mail, más el resumen.
func (s *Service) ListAbandoned(ctx context.Context, days int) (Abandoned, error) {
	const op = "recoveryapp.ListAbandoned"
	if days == 0 {
		days = recovery.DefaultDays
	}
	if days < 1 || days > recovery.MaxAgeDays {
		return Abandoned{}, domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("days va de 1 a %d: Tiendanube no devuelve carritos más viejos", recovery.MaxAgeDays))
	}
	now := s.now()
	all, err := s.checkouts.ListAbandonedCheckouts(ctx, now.AddDate(0, 0, -days))
	if err != nil {
		return Abandoned{}, err
	}
	out := make([]recovery.Checkout, 0, len(all))
	for _, c := range all {
		if c.Recoverable(now) {
			out = append(out, c)
		}
	}
	return Abandoned{Days: days, Summary: recovery.Summarize(out), Checkouts: out}, nil
}

// Propose guarda el mail que escribió Duet como pendiente. No manda nada.
func (s *Service) Propose(ctx context.Context, d recovery.Draft) (recovery.Email, error) {
	const op = "recoveryapp.Propose"
	d = d.Normalize()
	if d.CheckoutID <= 0 {
		return recovery.Email{}, invalid(op, fmt.Errorf("%w: falta el id del carrito", recovery.ErrInvalidDraft))
	}
	c, err := s.checkouts.GetCheckout(ctx, d.CheckoutID)
	if err != nil {
		return recovery.Email{}, err
	}
	if err := d.Validate(c); err != nil {
		return recovery.Email{}, invalid(op, err)
	}
	if err := s.checkRecipient(ctx, op, c); err != nil {
		return recovery.Email{}, err
	}
	if err := s.releaseExpired(ctx, c.ID); err != nil {
		return recovery.Email{}, err
	}
	e, err := s.store.CreateRecoveryEmail(ctx, recovery.NewEmail(c, d, s.now()))
	if err != nil {
		return recovery.Email{}, wrapDomain(op, err)
	}
	return e, nil
}

// Get lee un mail (para la página de aprobación).
func (s *Service) Get(ctx context.Context, id int64) (recovery.Email, error) {
	return s.store.GetRecoveryEmail(ctx, id)
}

// checkRecipient: el carrito tiene que estar abierto, tener mail, no pasar los
// 30 días, y la persona no tiene que haberse dado de baja.
func (s *Service) checkRecipient(ctx context.Context, op string, c recovery.Checkout) error {
	now := s.now()
	switch {
	case c.Completed():
		return invalid(op, fmt.Errorf("%w: ya se convirtió en compra", recovery.ErrNotRecoverable))
	case recovery.NormalizeAddress(c.ContactEmail) == "":
		return invalid(op, fmt.Errorf("%w: no tiene un mail válido", recovery.ErrNotRecoverable))
	case c.TooOld(now):
		return invalid(op, fmt.Errorf("%w: tiene más de %d días", recovery.ErrNotRecoverable, recovery.MaxAgeDays))
	}
	out, err := s.store.IsUnsubscribed(ctx, recovery.NormalizeAddress(c.ContactEmail))
	if err != nil {
		return err
	}
	if out {
		return invalid(op, recovery.ErrUnsubscribed)
	}
	return nil
}

// releaseExpired marca vencida la propuesta pendiente del carrito que pasó
// las 48 horas, para que se pueda proponer otra.
func (s *Service) releaseExpired(ctx context.Context, checkoutID int64) error {
	e, ok, err := s.store.BlockingRecoveryEmail(ctx, checkoutID)
	if err != nil || !ok || !e.Expired(s.now()) {
		return err
	}
	return s.store.UpdateRecoveryEmail(ctx, e.WithStatus(recovery.StatusExpired, "nadie lo aprobó en 48 horas"), recovery.StatusPending)
}

// startOfDay es la medianoche de hoy en la zona de la cuenta.
func (s *Service) startOfDay() time.Time {
	t := s.now().In(s.loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, s.loc)
}

func invalid(op string, err error) error { return domain.NewError(domain.KindInvalidInput, op, err) }

// wrapDomain deja como entrada inválida los errores que tiene que leer Duet.
func wrapDomain(op string, err error) error {
	if err == recovery.ErrAlreadyProposed {
		return invalid(op, err)
	}
	return err
}
