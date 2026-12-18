// Package campaignapp manda el mail de campaña a un grupo de clientes
// (DECISIONES.md #62): guarda la propuesta de Duet, la aprueba sólo con el
// código de Franco (ahí congela el grupo, lo parte en A y B al azar y crea los
// cupones) y después la manda de a partes con un trabajo fijo.
package campaignapp

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// Acciones que verifica el código de Franco.
const (
	ActionApproveMailCampaign = "approve_mail_campaign"
	ActionStopMailCampaign    = "stop_mail_campaign"
)

const (
	// DefaultStoreURL es la tienda; el botón tiene que llevar ahí.
	DefaultStoreURL  = "https://www.mashats.com.ar/"
	defaultStoreName = "Más Hats"
	// MaxList es lo más que devuelve List.
	MaxList = 20
	// CheckInterval es cada cuánto mira si hay mails para mandar.
	CheckInterval = 5 * time.Minute
	// DefaultPace separa un envío del siguiente: Resend deja 2 por segundo.
	DefaultPace = 600 * time.Millisecond
	// stuckAfter: un "sending" más viejo quedó colgado por un corte.
	stuckAfter = 30 * time.Minute
)

// Products lee los productos de Tiendanube (con stock y foto).
type Products interface {
	GetProduct(ctx context.Context, id int64) (store.Product, error)
}

// Coupons crea, borra y cuenta los cupones compartidos de cada mitad.
type Coupons interface {
	CreateCampaignCoupon(ctx context.Context, c mailcampaign.Coupon) (int64, error)
	DeleteCoupon(ctx context.Context, id int64) error
	CouponUses(ctx context.Context, id int64) (int, error)
}

// Unsubscribes es la lista de bajas, la misma de todos los mails.
type Unsubscribes interface {
	IsUnsubscribed(ctx context.Context, address string) (bool, error)
	Unsubscribe(ctx context.Context, address string, at time.Time) error
}

// Links arma el link de baja de cada mail y el de la prueba, que no da de
// baja a nadie.
type Links interface {
	CampaignUnsubscribe(recipientID int64) string
	CampaignTestUnsubscribe(testID int64) string
	// CampaignImage es el link público de la imagen principal de una versión.
	CampaignImage(campaignID int64, label, token string) string
}

// Deps son las piezas del servicio.
type Deps struct {
	Store    ports.MailCampaignStore
	Products Products
	Coupons  Coupons
	Orders   ports.PaidOrderGateway
	Unsubs   Unsubscribes
	Mailer   ports.Mailer
	Verifier registryapp.ApprovalVerifier
	Links    Links
	Images   Images // nil = el mail no puede llevar imagen
	Quota    Quota
}

// Quota es el cupo diario de mails (lo implementa *mailquotaapp.Service):
// las campañas usan el de campaña y las pruebas el de prueba.
type Quota interface {
	Kind(ctx context.Context, k mailquota.Kind) (mailquota.KindReport, error)
	Gate(k mailquota.Kind, mails int) mailquota.Gate
}

// Config son los límites y el aspecto del mail. El tope diario es el cupo
// de mails de campaña (Quota).
type Config struct {
	LogoURL      string
	StoreName    string
	StoreURL     string
	AllowedHosts []string // adonde pueden llevar el botón y los productos
	Pace         time.Duration
	// TestRecipients son los mails de confianza de Franco para la prueba
	// obligatoria (TEST_MAIL_RECIPIENTS). Vacío = no se puede aprobar.
	TestRecipients []string
}

// Service es el mail de campaña.
type Service struct {
	d     Deps
	cfg   Config
	loc   *time.Location
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
	perm  func(n int) []int
}

// New arma el servicio.
func New(d Deps, cfg Config, loc *time.Location, now func() time.Time) *Service {
	if cfg.StoreName == "" {
		cfg.StoreName = defaultStoreName
	}
	if cfg.StoreURL == "" {
		cfg.StoreURL = DefaultStoreURL
	}
	if len(cfg.AllowedHosts) == 0 {
		cfg.AllowedHosts = []string{"www.mashats.com.ar", "mashats.com.ar"}
	}
	return &Service{d: d, cfg: cfg, loc: loc, now: now, sleep: sleepCtx, perm: rand.Perm}
}

// DailyCap es el tope diario de mails de campaña, entre todas.
func (s *Service) DailyCap(ctx context.Context) (int, error) {
	q, err := s.d.Quota.Kind(ctx, mailquota.KindCampaign)
	if err != nil {
		return 0, fmt.Errorf("leer el cupo de mails de campaña: %w", err)
	}
	return q.Cap, nil
}

// Proposal es la campaña guardada y lo que se sabe hoy del grupo.
type Proposal struct {
	Campaign   mailcampaign.Campaign
	Audience   int
	PerVersion int
	DaysNeeded int
	LastDay    time.Time
	Products   map[int64]ProductCard
}

// Propose valida y guarda la campaña de Duet, pendiente del código. No
// manda nada ni crea cupones.
func (s *Service) Propose(ctx context.Context, d mailcampaign.Draft) (Proposal, error) {
	const op = "campaignapp.Propose"
	dailyCap, err := s.DailyCap(ctx)
	if err != nil {
		return Proposal{}, err
	}
	c, err := mailcampaign.New(d, mailcampaign.Rules{DailyCap: dailyCap, AllowedHosts: s.cfg.AllowedHosts, Location: s.loc}, s.now())
	if err != nil {
		return Proposal{}, invalid(op, err)
	}
	if err := s.checkImages(ctx, c); err != nil {
		return Proposal{}, err
	}
	cards, err := s.sellableProducts(ctx, c)
	if err != nil {
		return Proposal{}, err
	}
	audience, err := s.audience(ctx, c)
	if err != nil {
		return Proposal{}, err
	}
	saved, err := s.d.Store.CreateMailCampaign(ctx, c)
	if err != nil {
		return Proposal{}, err
	}
	saved = saved.InLocation(s.loc)
	largest := largestVersion(len(audience), len(c.Versions))
	return Proposal{Campaign: saved, Audience: len(audience), PerVersion: largest, DaysNeeded: saved.DaysNeeded(largest),
		LastDay: saved.LastSendDay(largest), Products: cards}, nil
}

// Get lee una campaña, con las fechas en la zona de la cuenta.
func (s *Service) Get(ctx context.Context, id int64) (mailcampaign.Campaign, error) {
	c, err := s.d.Store.GetMailCampaign(ctx, id)
	if err != nil {
		return mailcampaign.Campaign{}, err
	}
	return c.InLocation(s.loc), nil
}

// List son las últimas campañas.
func (s *Service) List(ctx context.Context, limit int) ([]mailcampaign.Campaign, error) {
	const op = "campaignapp.List"
	if limit < 1 || limit > MaxList {
		return nil, invalid(op, fmt.Errorf("limit va de 1 a %d", MaxList))
	}
	cs, err := s.d.Store.ListMailCampaigns(ctx, limit)
	if err != nil {
		return nil, err
	}
	for i := range cs {
		cs[i] = cs[i].InLocation(s.loc)
	}
	return cs, nil
}

// Approve verifica el código de Franco y arranca la campaña: congela el
// grupo, lo parte en mitades al azar y crea los cupones. seen es la huella
// de la prueba que Franco marcó como vista: sin una prueba del contenido de
// hoy, marcada, no se pide el código (DECISIONES.md #63).
func (s *Service) Approve(ctx context.Context, id int64, proof, seen string) (mailcampaign.Campaign, error) {
	const op = "campaignapp.Approve"
	c, err := s.Get(ctx, id)
	if err != nil {
		return mailcampaign.Campaign{}, err
	}
	switch {
	case c.Status != mailcampaign.StatusPending:
		return c, invalid(op, mailcampaign.ErrNotPending)
	case c.Expired(s.now()):
		return c, invalid(op, mailcampaign.ErrApprovalExpired)
	case c.StartsInPast(s.now()):
		return c, invalid(op, fmt.Errorf("%w: la fecha de inicio (%s) ya pasó; pedile a Duet que la proponga de nuevo",
			mailcampaign.ErrInvalid, c.StartDate.Format("02/01")))
	}
	// Imagen, stock, grupo y prueba antes del código: si no se puede
	// aprobar, el código no se gasta.
	if err := s.checkImages(ctx, c); err != nil {
		return c, err
	}
	cards, err := s.sellableProducts(ctx, c)
	if err != nil {
		return c, err
	}
	audience, err := s.audience(ctx, c)
	if err != nil {
		return c, err
	}
	if err := s.checkTest(ctx, c, cards, seen); err != nil {
		return c, err
	}
	identity, err := s.verify(ctx, ActionApproveMailCampaign, id, proof)
	if err != nil {
		return c, err
	}
	labels := make([]string, len(c.Versions))
	for i, v := range c.Versions {
		labels[i] = v.Label
	}
	group := mailcampaign.Split(audience, labels, s.perm(len(audience)))
	return s.start(ctx, c, identity, group)
}

// start crea los cupones y guarda la campaña aprobada. Si algo falla, borra
// los cupones que llegó a crear.
func (s *Service) start(ctx context.Context, c mailcampaign.Campaign, identity string, group []mailcampaign.Recipient) (mailcampaign.Campaign, error) {
	keep := context.WithoutCancel(ctx)
	var end *time.Time
	versions := append([]mailcampaign.Version(nil), c.Versions...)
	if c.HasOffer() {
		e := c.PlanCouponEnd(largestVersion(len(group), len(versions)))
		end = &e
		created, err := s.createCoupons(ctx, c, versions, e)
		if err != nil {
			return c, errors.Join(err, s.dropCoupons(keep, created))
		}
		versions = created
	}
	on := c.Approved(identity, s.now(), versions, end, len(group))
	if err := s.d.Store.StartMailCampaign(keep, on, group); err != nil {
		// Si la base guardó pero se cortó la respuesta, la campaña ya sale
		// con estos cupones: no se borran.
		if got, gerr := s.d.Store.GetMailCampaign(keep, c.ID); gerr == nil && got.Status == mailcampaign.StatusSending {
			return got.InLocation(s.loc), nil
		}
		return c, errors.Join(fmt.Errorf("guardar la campaña %d aprobada: %w", c.ID, err), s.dropCoupons(keep, versions))
	}
	return on, nil
}

func (s *Service) createCoupons(ctx context.Context, c mailcampaign.Campaign, versions []mailcampaign.Version, end time.Time) ([]mailcampaign.Version, error) {
	out := append([]mailcampaign.Version(nil), versions...)
	for i, v := range out {
		if v.Offer.Kind == mailcampaign.OfferNone {
			continue
		}
		id, err := s.d.Coupons.CreateCampaignCoupon(ctx, c.CouponFor(v, end))
		if err != nil {
			return out, fmt.Errorf("Tiendanube no creó el cupón %s: %w", v.Offer.Code, err)
		}
		out[i].Offer.CouponID = id
	}
	return out, nil
}

// dropCoupons borra los cupones creados; devuelve el error para avisar qué borrar a mano.
func (s *Service) dropCoupons(ctx context.Context, versions []mailcampaign.Version) error {
	var errs []error
	for _, v := range versions {
		if v.Offer.CouponID == 0 {
			continue
		}
		if err := s.d.Coupons.DeleteCoupon(ctx, v.Offer.CouponID); err != nil && domain.KindOf(err) != domain.KindNotFound {
			errs = append(errs, fmt.Errorf("no se pudo borrar el cupón %s: borralo a mano en Tiendanube: %w", v.Offer.Code, err))
		}
	}
	return errors.Join(errs...)
}

// Stop verifica el código de Franco y frena el resto del envío. Los
// cupones que ya salieron siguen valiendo.
func (s *Service) Stop(ctx context.Context, id int64, proof string) (mailcampaign.Campaign, error) {
	const op = "campaignapp.Stop"
	c, err := s.Get(ctx, id)
	if err != nil {
		return mailcampaign.Campaign{}, err
	}
	if c.Status != mailcampaign.StatusSending {
		return c, invalid(op, mailcampaign.ErrNotSending)
	}
	identity, err := s.verify(ctx, ActionStopMailCampaign, id, proof)
	if err != nil {
		return c, err
	}
	off := c.Stopped(identity, "la frenó Franco", s.now())
	if err := s.d.Store.StopMailCampaign(context.WithoutCancel(ctx), off); err != nil {
		return c, fmt.Errorf("frenar la campaña %d: %w", id, err)
	}
	return off, nil
}

// Unsubscribe da de baja a la persona del link firmado.
func (s *Service) Unsubscribe(ctx context.Context, recipientID int64) error {
	r, err := s.d.Store.GetCampaignRecipient(ctx, recipientID)
	if err != nil {
		return err
	}
	if r.Email == "" { // pidió borrar sus datos: ya no hay a quién mandarle
		return nil
	}
	return s.d.Unsubs.Unsubscribe(ctx, r.Email, s.now())
}

// audience es el grupo de hoy; vacío o de más es un error para Duet.
func (s *Service) audience(ctx context.Context, c mailcampaign.Campaign) ([]mailcampaign.Recipient, error) {
	const op = "campaignapp.audience"
	since := s.now().AddDate(0, 0, -mailcampaign.RecentlyMailedDays)
	rs, err := s.d.Store.CampaignAudience(ctx, c.Segment, since, s.now())
	if err != nil {
		return nil, err
	}
	switch {
	case len(rs) == 0:
		return nil, invalid(op, mailcampaign.ErrNoRecipients)
	case len(rs) > mailcampaign.MaxRecipients:
		return nil, invalid(op, fmt.Errorf("%w: el grupo pasa las %d personas; achicalo o usá most_recent",
			mailcampaign.ErrInvalid, mailcampaign.MaxRecipients))
	}
	return rs, nil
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
	return mailcampaign.Day(s.now(), s.loc)
}

// largestVersion es la mitad más grande al repartir n entre k versiones.
func largestVersion(n, k int) int {
	if k <= 0 {
		return 0
	}
	return (n + k - 1) / k
}

func invalid(op string, err error) error { return domain.NewError(domain.KindInvalidInput, op, err) }

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// AudienceSize es cuántas personas entrarían hoy (para la página de
// aprobación de una campaña pendiente).
func (s *Service) AudienceSize(ctx context.Context, c mailcampaign.Campaign) (int, error) {
	rs, err := s.audience(ctx, c)
	if err != nil {
		return 0, err
	}
	return len(rs), nil
}

// Location es la zona de la cuenta: las fechas de la campaña son días de ahí.
func (s *Service) Location() *time.Location { return s.loc }
