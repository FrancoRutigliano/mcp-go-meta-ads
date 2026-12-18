// Package purchasemailapp manda el mail post compra (DECISIONES.md #60):
// guarda la plantilla que escribe Duet, la activa sólo con el código de
// Franco y, mientras esté activa, le manda el mail a cada pedido pagado.
package purchasemailapp

import (
	"context"
	"fmt"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// Acciones que verifica el código de Franco.
const (
	ActionApprovePurchaseTemplate = "approve_purchase_template"
	ActionStopPurchaseMail        = "stop_purchase_mail"
)

const (
	// DefaultStoreURL es adonde lleva el botón del mail.
	DefaultStoreURL = "https://www.mashats.com.ar/"
	// defaultStoreName va en el encabezado si no hay logo.
	defaultStoreName = "Más Hats"
	// MaxRecent es lo más que devuelve Status.
	MaxRecent = 50
	// stuckAfter: un mail que sigue "sending" después de esto quedó colgado
	// (se cortó el proceso); hay que revisar a mano si salió y su cupón.
	stuckAfter = 30 * time.Minute
)

// Links arma el link de baja de un mail post compra.
type Links interface {
	PurchaseUnsubscribe(mailID int64) string
}

// Unsubscribes es la lista de bajas, la misma de los mails de carrito.
type Unsubscribes interface {
	IsUnsubscribed(ctx context.Context, address string) (bool, error)
	Unsubscribe(ctx context.Context, address string, at time.Time) error
}

// Quota es el cupo diario de mails (lo implementa *mailquotaapp.Service).
type Quota interface {
	Kind(ctx context.Context, k mailquota.Kind) (mailquota.KindReport, error)
	Gate(k mailquota.Kind, mails int) mailquota.Gate
}

// Config es el aspecto del mail. El tope diario es el cupo de mails post
// compra (Quota).
type Config struct {
	LogoURL   string // https; sin logo va el nombre
	StoreName string // "" = Más Hats
	StoreURL  string // "" = DefaultStoreURL
}

// Deps son las piezas del servicio.
type Deps struct {
	Orders   ports.PaidOrderGateway
	Coupons  ports.CouponGateway
	Store    ports.PurchaseMailStore
	Unsubs   Unsubscribes
	Mailer   ports.Mailer
	Verifier registryapp.ApprovalVerifier
	Links    Links
	Quota    Quota
}

// Service es el mail post compra.
type Service struct {
	d   Deps
	cfg Config
	loc *time.Location
	now func() time.Time
}

// New arma el servicio.
func New(d Deps, cfg Config, loc *time.Location, now func() time.Time) *Service {
	if cfg.StoreName == "" {
		cfg.StoreName = defaultStoreName
	}
	if cfg.StoreURL == "" {
		cfg.StoreURL = DefaultStoreURL
	}
	return &Service{d: d, cfg: cfg, loc: loc, now: now}
}

// Propose guarda la plantilla que escribió Duet, pendiente del código.
func (s *Service) Propose(ctx context.Context, subject, body string) (purchasemail.Template, error) {
	const op = "purchasemailapp.Propose"
	t, err := purchasemail.NewTemplate(subject, body, s.now())
	if err != nil {
		return purchasemail.Template{}, invalid(op, err)
	}
	return s.d.Store.CreatePurchaseTemplate(ctx, t)
}

// GetTemplate lee una plantilla.
func (s *Service) GetTemplate(ctx context.Context, id int64) (purchasemail.Template, error) {
	return s.d.Store.GetPurchaseTemplate(ctx, id)
}

// Approve verifica el código de Franco y activa la plantilla: desde ahora
// cada compra pagada recibe este mail, con su cupón.
func (s *Service) Approve(ctx context.Context, id int64, proof string) (purchasemail.Template, error) {
	const op = "purchasemailapp.Approve"
	t, err := s.d.Store.GetPurchaseTemplate(ctx, id)
	if err != nil {
		return purchasemail.Template{}, err
	}
	switch {
	case t.Status != purchasemail.TemplatePending:
		return t, invalid(op, purchasemail.ErrNotPending)
	case t.Expired(s.now()):
		return t, invalid(op, purchasemail.ErrApprovalExpired)
	}
	identity, err := s.verify(ctx, ActionApprovePurchaseTemplate, id, proof)
	if err != nil {
		return t, err
	}
	on := t.Approved(identity, s.now())
	if err := s.d.Store.ActivatePurchaseTemplate(context.WithoutCancel(ctx), on); err != nil {
		return t, fmt.Errorf("%s: activar la plantilla %d: %w", op, id, err)
	}
	return on, nil
}

// Stop verifica el código de Franco y apaga el mail post compra.
func (s *Service) Stop(ctx context.Context, id int64, proof string) (purchasemail.Template, error) {
	const op = "purchasemailapp.Stop"
	t, err := s.d.Store.GetPurchaseTemplate(ctx, id)
	if err != nil {
		return purchasemail.Template{}, err
	}
	if t.Status != purchasemail.TemplateActive {
		return t, invalid(op, purchasemail.ErrNotActive)
	}
	identity, err := s.verify(ctx, ActionStopPurchaseMail, id, proof)
	if err != nil {
		return t, err
	}
	off := t.Stopped(identity, s.now())
	if err := s.d.Store.StopPurchaseTemplate(context.WithoutCancel(ctx), off); err != nil {
		return t, fmt.Errorf("%s: apagar la plantilla %d: %w", op, id, err)
	}
	return off, nil
}

// Overview es cómo viene el mail post compra.
type Overview struct {
	Active    *purchasemail.Template
	SentToday int
	DailyCap  int
	Recent    []purchasemail.Mail
	// Stuck son los mails de Recent que quedaron colgados en "sending".
	Stuck []int64
}

// Status devuelve la plantilla activa, los intentos de hoy (del cupo) y los últimos
// limit mails (1 a MaxRecent).
func (s *Service) Status(ctx context.Context, limit int) (Overview, error) {
	const op = "purchasemailapp.Status"
	if limit < 1 || limit > MaxRecent {
		return Overview{}, invalid(op, fmt.Errorf("limit va de 1 a %d", MaxRecent))
	}
	q, err := s.d.Quota.Kind(ctx, mailquota.KindPurchase)
	if err != nil {
		return Overview{}, err
	}
	out := Overview{SentToday: q.Used, DailyCap: q.Cap}
	t, ok, err := s.d.Store.ActivePurchaseTemplate(ctx)
	if err != nil {
		return Overview{}, err
	}
	if ok {
		out.Active = &t
	}
	if out.Recent, err = s.d.Store.RecentPurchaseMails(ctx, limit); err != nil {
		return Overview{}, err
	}
	for _, m := range out.Recent {
		if m.Status == purchasemail.StatusSending && s.now().Sub(m.CreatedAt) > stuckAfter {
			out.Stuck = append(out.Stuck, m.ID)
		}
	}
	return out, nil
}

// Unsubscribe da de baja a quien recibió el mail mailID (link firmado).
func (s *Service) Unsubscribe(ctx context.Context, mailID int64) (string, error) {
	m, err := s.d.Store.GetPurchaseMail(ctx, mailID)
	if err != nil {
		return "", err
	}
	if err := s.d.Unsubs.Unsubscribe(ctx, m.To, s.now()); err != nil {
		return "", err
	}
	return m.To, nil
}

func (s *Service) verify(ctx context.Context, action string, id int64, proof string) (string, error) {
	identity, err := s.d.Verifier.Verify(ctx, registryapp.ApprovalRequest{
		Action: action, SubjectID: id, ApprovedBy: "página de aprobación", Proof: proof})
	if err != nil {
		return "", err
	}
	if identity == "" {
		return "", registryapp.ErrApprovalUnverified
	}
	return identity, nil
}

func (s *Service) startOfDay() time.Time {
	n := s.now().In(s.loc)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, s.loc)
}

func invalid(op string, err error) error { return domain.NewError(domain.KindInvalidInput, op, err) }
