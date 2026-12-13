package app

import (
	"context"
	"fmt"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// GetAdSetTargeting lee la segmentación de un conjunto (sólo lectura).
type GetAdSetTargeting struct{ reader ports.MetaReader }

// NewGetAdSetTargeting construye el caso de uso.
func NewGetAdSetTargeting(reader ports.MetaReader) *GetAdSetTargeting {
	return &GetAdSetTargeting{reader: reader}
}

// Execute devuelve el conjunto con su segmentación.
func (uc *GetAdSetTargeting) Execute(ctx context.Context, adSetID string) (domain.AdSetTargeting, error) {
	return uc.reader.GetAdSetTargeting(ctx, adSetID)
}

// SearchTargeting busca intereses y lugares (sólo lectura).
type SearchTargeting struct{ reader ports.MetaReader }

// NewSearchTargeting construye el caso de uso.
func NewSearchTargeting(reader ports.MetaReader) *SearchTargeting {
	return &SearchTargeting{reader: reader}
}

// Execute devuelve las opciones con el id o la clave que pide la segmentación.
func (uc *SearchTargeting) Execute(ctx context.Context, s domain.TargetingSearch) ([]domain.TargetingOption, error) {
	return uc.reader.SearchTargeting(ctx, s)
}

// ProposeTargeting arma, sin efecto, el cambio de una dimensión de la
// segmentación de un conjunto (DECISIONES.md #39).
type ProposeTargeting struct {
	reader    ports.MetaReader
	store     ProposalStore
	accountID string
	now       func() time.Time
	ttl       time.Duration
}

// NewProposeTargeting construye el caso de uso para la cuenta accountID.
func NewProposeTargeting(reader ports.MetaReader, store ProposalStore, accountID string) *ProposeTargeting {
	return &ProposeTargeting{reader: reader, store: store, accountID: accountID, now: time.Now, ttl: defaultProposalTTL}
}

// Execute valida el cambio contra la segmentación actual y guarda la propuesta.
func (uc *ProposeTargeting) Execute(ctx context.Context, adSetID string, change domain.TargetingChange) (domain.Proposal, error) {
	const op = "app.ProposeTargeting"
	if err := change.Validate(); err != nil {
		return domain.Proposal{}, domain.NewError(domain.KindInvalidInput, op, err)
	}
	set, err := uc.reader.GetAdSetTargeting(ctx, adSetID)
	if err != nil {
		return domain.Proposal{}, err
	}
	before, err := checkTargetingTarget(set, change)
	if err != nil {
		return domain.Proposal{}, err
	}
	// Se prueba el cambio sobre la segmentación actual: lo que Meta rechazaría
	// (público incluido y excluido, edad fuera de los límites) se frena acá.
	if _, err := set.Targeting.Apply(change); err != nil {
		return domain.Proposal{}, domain.NewError(domain.KindInvalidInput, op, err)
	}
	names, err := checkTargetingAudiences(ctx, uc.reader, uc.accountID, change)
	if err != nil {
		return domain.Proposal{}, err
	}
	now := uc.now()
	p := domain.Proposal{
		ID: newProposalID(), Kind: domain.ProposalTargeting, CampaignID: set.CampaignID,
		CampaignName: uc.campaignName(ctx, set.CampaignID), Level: domain.LevelAdSet,
		EntityID: set.ID, EntityName: set.Name, Field: string(change.Dimension),
		Before: before, After: change.Canonical(), Active: set.Status == domain.CampaignActive,
		CreatedAt: now, ExpiresAt: now.Add(uc.ttl),
		Targeting: &domain.TargetingDraft{Change: change, Suggestion: change.IsSuggestionUnder(set.Targeting),
			AccountID: uc.accountID, AudienceNames: names, LocationBefore: set.Targeting.LocationFingerprint(),
			ReplacedLocations: set.Targeting.LocationsReplacedBy(change)},
	}
	uc.store.Save(p)
	return p, nil
}

// campaignName sólo sirve para mostrar: si Meta no responde, sigue sin nombre.
func (uc *ProposeTargeting) campaignName(ctx context.Context, id string) string {
	c, err := uc.reader.GetCampaign(ctx, id)
	if err != nil {
		return ""
	}
	return c.Name
}

// checkTargetingTarget verifica que el conjunto admita cambios y que el
// cambio cambie algo. Devuelve el valor actual de la dimensión.
func checkTargetingTarget(set domain.AdSetTargeting, change domain.TargetingChange) (string, error) {
	const op = "app.ProposeTargeting"
	if set.Status == domain.CampaignArchived || set.Status == domain.CampaignDeleted {
		return "", domain.NewError(domain.KindInvalidInput, op, domain.ErrNotEditable)
	}
	before := set.Targeting.Current(change.Dimension)
	if before == change.Canonical() {
		return "", domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("%w (%s)", domain.ErrTargetingUnchanged, before))
	}
	return before, nil
}

// checkTargetingAudiences verifica que los públicos a incluir o excluir sean
// de la cuenta y Meta los pueda usar. Devuelve sus nombres.
func checkTargetingAudiences(ctx context.Context, r ports.MetaReader, accountID string, change domain.TargetingChange) (map[string]string, error) {
	if change.Dimension != domain.DimIncludeAudiences && change.Dimension != domain.DimExcludeAudiences {
		return nil, nil
	}
	names := make(map[string]string, len(change.Values))
	for _, id := range change.Values {
		a, err := r.GetCustomAudience(ctx, id)
		if err != nil {
			return nil, err
		}
		if !a.UsableIn(accountID) {
			return nil, domain.NewError(domain.KindInvalidInput, "app.ProposeTargeting",
				fmt.Errorf("%w: %s (%s)", domain.ErrBadTargetingAudience, id, a.Name))
		}
		names[id] = a.Name
	}
	return names, nil
}
