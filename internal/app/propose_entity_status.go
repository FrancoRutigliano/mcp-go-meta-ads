package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// statusTarget es un conjunto o un anuncio con lo que hace falta para pausarlo o
// activarlo: su estado, dónde está y cuánto puede gastar por día.
type statusTarget struct {
	ID           string
	Name         string
	Status       domain.CampaignStatus
	Level        domain.BudgetLevel
	CampaignID   string
	CampaignName string
	Editable     bool
	// ParentsActive: la campaña (y el conjunto, si es un anuncio) están
	// activos, así que activar empieza a gastar enseguida.
	ParentsActive bool
	// DailyCost es el presupuesto diario de quien administra la plata (el
	// conjunto o la campaña). nil si es un presupuesto total.
	DailyCost *domain.Money
}

// loadStatusTarget lee de Meta el conjunto o el anuncio. Lo que hay arriba
// (conjunto y campaña) se lee sólo si withParents: hace falta para activar (el
// costo), pero una pausa no puede quedar trabada porque falle esa lectura.
func loadStatusTarget(ctx context.Context, r ports.MetaReader, kind domain.ProposalKind, id string, withParents bool) (statusTarget, error) {
	switch kind {
	case domain.ProposalAdSetStatus:
		return loadAdSetTarget(ctx, r, id, withParents)
	case domain.ProposalAdStatus:
		return loadAdTarget(ctx, r, id, withParents)
	default:
		return statusTarget{}, domain.NewError(domain.KindInvalidInput, "app.loadStatusTarget",
			fmt.Errorf("tipo de propuesta no soportado: %q", kind))
	}
}

func loadAdSetTarget(ctx context.Context, r ports.MetaReader, id string, withParents bool) (statusTarget, error) {
	set, err := r.GetAdSet(ctx, id)
	if err != nil {
		return statusTarget{}, err
	}
	if set.ID != id || set.CampaignID == "" {
		return statusTarget{}, wrongEntity(id)
	}
	t := statusTarget{ID: set.ID, Name: set.Name, Status: set.Status, Level: domain.LevelAdSet,
		CampaignID: set.CampaignID, Editable: set.Editable()}
	if !withParents {
		return t, nil
	}
	campaign, err := r.GetCampaign(ctx, set.CampaignID)
	if err != nil {
		return statusTarget{}, err
	}
	return t.withParents(campaign, set, campaign.Status == domain.CampaignActive), nil
}

func loadAdTarget(ctx context.Context, r ports.MetaReader, id string, withParents bool) (statusTarget, error) {
	ad, err := r.GetAd(ctx, id)
	if err != nil {
		return statusTarget{}, err
	}
	if ad.ID != id || ad.AdSetID == "" || ad.CampaignID == "" {
		return statusTarget{}, wrongEntity(id)
	}
	t := statusTarget{ID: ad.ID, Name: ad.Name, Status: ad.Status, Level: domain.LevelAd,
		CampaignID: ad.CampaignID, Editable: ad.Editable()}
	if !withParents {
		return t, nil
	}
	set, err := r.GetAdSet(ctx, ad.AdSetID)
	if err != nil {
		return statusTarget{}, err
	}
	campaign, err := r.GetCampaign(ctx, set.CampaignID)
	if err != nil {
		return statusTarget{}, err
	}
	active := campaign.Status == domain.CampaignActive && set.Status == domain.CampaignActive
	return t.withParents(campaign, set, active), nil
}

// withParents devuelve una copia con lo que aportan el conjunto y la campaña.
func (t statusTarget) withParents(c domain.Campaign, s domain.AdSet, active bool) statusTarget {
	t.CampaignName = c.Name
	t.ParentsActive = active
	t.DailyCost = spendingDailyCost(c, s)
	return t
}

// wrongEntity: Meta devolvió otra cosa que lo pedido (por ejemplo, el id de un
// conjunto en la herramienta de anuncios). Se rechaza en vez de seguir con
// datos vacíos.
func wrongEntity(id string) error {
	return domain.NewError(domain.KindNotFound, "app.loadStatusTarget", fmt.Errorf("%w: %s", domain.ErrWrongEntity, id))
}

// spendingDailyCost es lo que se reserva del tope al activar un conjunto o un
// anuncio: el presupuesto diario entero de quien administra la plata. Se cuenta
// de más a propósito (DECISIONES.md #37): Meta puede gastar todo ese presupuesto
// en lo que se activa. nil si el presupuesto es total: no hay un monto diario.
func spendingDailyCost(c domain.Campaign, s domain.AdSet) *domain.Money {
	budget := c.Budget
	if s.ManagesOwnBudget() {
		budget = s.Budget
	}
	if budget == nil || budget.Type != domain.BudgetDaily {
		return nil
	}
	amount := budget.Amount
	return &amount
}

// ProposeEntityStatus arma (sin aplicar) la pausa o activación de un conjunto
// de anuncios o de un anuncio. Es de sólo lectura: no toca Meta.
type ProposeEntityStatus struct {
	reader ports.MetaReader
	store  ProposalStore
	now    func() time.Time
	ttl    time.Duration
}

// NewProposeEntityStatus construye el caso de uso con reloj real y TTL default.
func NewProposeEntityStatus(reader ports.MetaReader, store ProposalStore) *ProposeEntityStatus {
	return &ProposeEntityStatus{reader: reader, store: store, now: time.Now, ttl: defaultProposalTTL}
}

// Execute arma la propuesta. kind es ProposalAdSetStatus o ProposalAdStatus.
func (uc *ProposeEntityStatus) Execute(ctx context.Context, kind domain.ProposalKind, id string, action domain.CampaignAction) (domain.Proposal, error) {
	const op = "app.ProposeEntityStatus"

	if err := validateStatusRequest(kind, id, action); err != nil {
		return domain.Proposal{}, domain.NewError(domain.KindInvalidInput, op, err)
	}
	t, err := loadStatusTarget(ctx, uc.reader, kind, id, action == domain.ActionActivate)
	if err != nil {
		return domain.Proposal{}, err
	}
	if !t.Editable {
		return domain.Proposal{}, domain.NewError(domain.KindInvalidInput, op, domain.ErrNotEditable)
	}
	target := action.TargetStatus()
	if t.Status == target && target == domain.CampaignActive && !t.ParentsActive {
		// Está activo pero no entrega: lo que hay que activar es lo de arriba.
		return domain.Proposal{}, domain.NewError(domain.KindInvalidInput, op, domain.ErrParentPaused)
	}
	if t.Status == target {
		return domain.Proposal{}, domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("%w (%s)", domain.ErrAlreadyInState, target))
	}

	if t.CampaignName == "" {
		t.CampaignName = uc.campaignNameOrEmpty(ctx, t.CampaignID)
	}
	now := uc.now()
	p := domain.Proposal{
		ID: newProposalID(), Kind: kind, CampaignID: t.CampaignID, CampaignName: t.CampaignName,
		Level: t.Level, EntityID: t.ID, EntityName: t.Name, Field: "estado",
		Before: string(t.Status), After: string(target), CreatedAt: now, ExpiresAt: now.Add(uc.ttl),
		Active: t.ParentsActive,
	}
	if action == domain.ActionActivate {
		p.DailyCost = t.DailyCost
	}
	uc.store.Save(p)
	return p, nil
}

// campaignNameOrEmpty sólo sirve para mostrar el nombre en una pausa: si Meta
// no responde, la pausa sigue igual (se muestra el id).
func (uc *ProposeEntityStatus) campaignNameOrEmpty(ctx context.Context, id string) string {
	c, err := uc.reader.GetCampaign(ctx, id)
	if err != nil {
		slog.Warn("no se pudo leer el nombre de la campaña; la propuesta sigue", "campaña_id", id, "error", err)
		return ""
	}
	return c.Name
}

func validateStatusRequest(kind domain.ProposalKind, id string, action domain.CampaignAction) error {
	switch {
	case kind != domain.ProposalAdSetStatus && kind != domain.ProposalAdStatus:
		return fmt.Errorf("tipo de propuesta no soportado: %q", kind)
	case !action.Valid():
		return fmt.Errorf("acción no soportada: %q", action)
	case !domain.ValidMetaID(id):
		return fmt.Errorf("el id tiene que ser un número de Meta: %q", id)
	}
	return nil
}
