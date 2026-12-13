package app

import (
	"context"
	"fmt"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// GetAudiences lista los públicos de la cuenta (sólo lectura).
type GetAudiences struct{ reader ports.MetaReader }

// NewGetAudiences construye el caso de uso.
func NewGetAudiences(reader ports.MetaReader) *GetAudiences { return &GetAudiences{reader: reader} }

// Execute devuelve los públicos personalizados, similares y guardados.
func (uc *GetAudiences) Execute(ctx context.Context) ([]domain.AudienceInfo, error) {
	return uc.reader.ListAudiences(ctx)
}

// ProposeAudience arma, sin efecto, la propuesta de crear un público. Lee en
// Meta la fuente (píxel, Instagram o público de origen) para que lo que se
// confirma sea exactamente lo propuesto.
type ProposeAudience struct {
	reader    ports.MetaReader
	store     ProposalStore
	accountID string
	now       func() time.Time
	ttl       time.Duration
}

// NewProposeAudience construye el caso de uso para la cuenta accountID
// ("act_...").
func NewProposeAudience(reader ports.MetaReader, store ProposalStore, accountID string) *ProposeAudience {
	return &ProposeAudience{reader: reader, store: store, accountID: accountID, now: time.Now, ttl: defaultProposalTTL}
}

// Execute valida el público, resuelve su fuente y guarda la propuesta.
func (uc *ProposeAudience) Execute(ctx context.Context, spec domain.AudienceSpec) (domain.Proposal, error) {
	const op = "app.ProposeAudience"
	if err := spec.Validate(); err != nil {
		return domain.Proposal{}, domain.NewError(domain.KindInvalidInput, op, err)
	}
	draft, err := resolveAudienceSource(ctx, uc.reader, uc.accountID, spec)
	if err != nil {
		return domain.Proposal{}, err
	}
	now := uc.now()
	p := domain.Proposal{
		ID: newProposalID(), Kind: domain.ProposalNewAudience,
		EntityID: uc.accountID, EntityName: "cuenta publicitaria", Field: "público",
		After: spec.Canonical(), CreatedAt: now, ExpiresAt: now.Add(uc.ttl), Audience: &draft,
	}
	uc.store.Save(p)
	return p, nil
}

// resolveAudienceSource lee la fuente del público. Se usa al proponer y otra
// vez al confirmar, para detectar que cambió.
func resolveAudienceSource(ctx context.Context, r ports.MetaReader, accountID string, spec domain.AudienceSpec) (domain.AudienceDraft, error) {
	const op = "app.resolveAudienceSource"
	if spec.Source() == domain.SourceAudience {
		return lookalikeOrigin(ctx, r, accountID, spec)
	}
	sources, err := r.GetAudienceSources(ctx)
	if err != nil {
		return domain.AudienceDraft{}, err
	}
	ids, what := sources.PixelIDs, "píxel"
	if spec.Source() == domain.SourceInstagram {
		ids, what = sources.InstagramIDs, "cuenta de Instagram"
	}
	switch len(ids) {
	case 0:
		return domain.AudienceDraft{}, domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("%w: falta un %s", domain.ErrNoAudienceSource, what))
	case 1:
		return domain.AudienceDraft{Spec: spec, Name: spec.DefaultName(""), SourceID: ids[0]}, nil
	default:
		return domain.AudienceDraft{}, domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("%w: hay %d (%s)", domain.ErrAmbiguousAudienceSource, len(ids), what))
	}
}

func lookalikeOrigin(ctx context.Context, r ports.MetaReader, accountID string, spec domain.AudienceSpec) (domain.AudienceDraft, error) {
	const op = "app.resolveAudienceSource"
	origin, err := r.GetCustomAudience(ctx, spec.OriginID)
	if err != nil {
		return domain.AudienceDraft{}, err
	}
	switch {
	case !origin.CanSeedLookalike(accountID):
		return domain.AudienceDraft{}, domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("%w: tiene que ser un público personalizado de esta cuenta (no un similar ni uno guardado)", domain.ErrBadLookalikeOrigin))
	case !origin.Ready:
		return domain.AudienceDraft{}, domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("%w: Meta todavía no lo puede usar (%s)", domain.ErrBadLookalikeOrigin, origin.Status))
	}
	return domain.AudienceDraft{Spec: spec, Name: spec.DefaultName(origin.Name),
		SourceID: origin.ID, SourceName: origin.Name}, nil
}
