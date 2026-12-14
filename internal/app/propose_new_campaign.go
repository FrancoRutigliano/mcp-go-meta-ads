package app

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// ProposeNewCampaign arma, sin efecto, una campaña de ventas con su conjunto.
// Las dos nacen pausadas: activarlas es otra propuesta aprobada, que reserva
// el presupuesto diario (DECISIONES.md #43).
type ProposeNewCampaign struct {
	reader    ports.MetaReader
	store     ProposalStore
	accountID string
	now       func() time.Time
	ttl       time.Duration
}

// NewProposeNewCampaign construye el caso de uso para la cuenta accountID
// ("act_...").
func NewProposeNewCampaign(reader ports.MetaReader, store ProposalStore, accountID string) *ProposeNewCampaign {
	return &ProposeNewCampaign{reader: reader, store: store, accountID: accountID, now: time.Now, ttl: defaultProposalTTL}
}

// Execute valida el pedido, lee el píxel y los públicos en Meta y guarda la
// propuesta.
func (uc *ProposeNewCampaign) Execute(ctx context.Context, req domain.NewCampaignRequest) (domain.Proposal, error) {
	draft, err := loadCampaignDraft(ctx, uc.reader, uc.accountID, req)
	if err != nil {
		return domain.Proposal{}, err
	}
	now := uc.now()
	p := domain.Proposal{
		ID: newProposalID(), Kind: domain.ProposalNewCampaign,
		EntityID: uc.accountID, EntityName: "cuenta publicitaria", Field: "campaña nueva",
		After: draft.Name, CreatedAt: now, ExpiresAt: now.Add(uc.ttl), NewCampaign: &draft,
	}
	uc.store.Save(p)
	return p, nil
}

// loadCampaignDraft arma la segmentación y lee lo que hace falta en Meta: el
// único píxel de la cuenta y los públicos incluidos o excluidos. Se usa al
// proponer y otra vez al confirmar, para detectar cambios.
func loadCampaignDraft(ctx context.Context, r ports.MetaReader, accountID string, req domain.NewCampaignRequest) (domain.CampaignDraft, error) {
	const op = "app.ProposeNewCampaign"
	targeting, err := req.BuildTargeting()
	if err != nil {
		return domain.CampaignDraft{}, domain.NewError(domain.KindInvalidInput, op, err)
	}
	pixelID, err := onlyPixel(ctx, r)
	if err != nil {
		return domain.CampaignDraft{}, err
	}
	names := map[string]string{}
	for _, c := range req.Targeting {
		found, err := checkTargetingAudiences(ctx, r, accountID, c)
		if err != nil {
			return domain.CampaignDraft{}, err
		}
		maps.Copy(names, found)
	}
	return domain.CampaignDraft{Name: req.Name, DailyBudget: req.DailyBudget, Changes: req.Targeting,
		Targeting: targeting, PixelID: pixelID, AudienceNames: names}, nil
}

// onlyPixel devuelve el píxel de la cuenta. Con ninguno o con varios no se
// elige a ciegas.
func onlyPixel(ctx context.Context, r ports.MetaReader) (string, error) {
	const op = "app.ProposeNewCampaign"
	sources, err := r.GetAudienceSources(ctx)
	if err != nil {
		return "", err
	}
	switch len(sources.PixelIDs) {
	case 0:
		return "", domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("%w: falta un píxel", domain.ErrNoAudienceSource))
	case 1:
		return sources.PixelIDs[0], nil
	default:
		return "", domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("%w: hay %d píxeles", domain.ErrAmbiguousAudienceSource, len(sources.PixelIDs)))
	}
}

// applyNewCampaign relee el píxel y los públicos antes de crear: si cambiaron,
// no crea nada. Crea primero la campaña y después el conjunto; si el conjunto
// falla, la campaña ya existe (pausada, vacía, sin gasto) y es una creación
// a medias.
func (uc *ConfirmProposal) applyNewCampaign(ctx context.Context, p domain.Proposal) (created, error) {
	const op = "app.ConfirmProposal"
	d := p.NewCampaign
	if d == nil {
		return created{}, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("la propuesta no trae la campaña"))
	}
	now, err := loadCampaignDraft(ctx, uc.reader, p.TargetID(), campaignRequestOf(d))
	if err != nil {
		if domain.KindOf(err) == domain.KindInvalidInput {
			return created{}, err
		}
		return created{}, notWritten(err)
	}
	if now.PixelID != d.PixelID {
		return created{}, domain.NewError(domain.KindInvalidInput, op, domain.ErrPixelDrifted)
	}
	campaignID, err := uc.writer.CreateCampaign(ctx, d.Name)
	if err != nil {
		if definitelyNotApplied(err) {
			return created{}, err
		}
		return created{}, domain.NewError(domain.KindOf(err), op, fmt.Errorf("%w: %w", domain.ErrCampaignUncertain, err))
	}
	adSetID, err := uc.writer.CreateAdSet(ctx, domain.NewAdSet{CampaignID: campaignID, Name: domain.AdSetNameFor(d.Name),
		DailyBudget: d.DailyBudget, Targeting: d.Targeting, PixelID: d.PixelID})
	if err != nil {
		partial := &domain.CampaignPartialError{CampaignID: campaignID, Cause: err, Uncertain: !definitelyNotApplied(err)}
		return created{}, domain.NewError(domain.KindUpstream, op, partial)
	}
	return created{ID: campaignID, AdSetID: adSetID}, nil
}

// campaignRequestOf es el pedido que originó el borrador.
func campaignRequestOf(d *domain.CampaignDraft) domain.NewCampaignRequest {
	return domain.NewCampaignRequest{Name: d.Name, DailyBudget: d.DailyBudget, Targeting: d.Changes}
}
