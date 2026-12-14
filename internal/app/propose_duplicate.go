package app

import (
	"context"
	"fmt"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// duplicatePlan es lo que se leyó de Meta para copiar: el origen, dónde está
// hoy y el destino.
type duplicatePlan struct {
	Level          domain.BudgetLevel
	SourceID       string
	SourceName     string
	SourceParentID string
	CampaignID     string
	DestID         string
	DestName       string
}

// loadDuplicate lee el origen y el destino y verifica que la copia tenga
// sentido: los dos existen, ninguno está archivado y un anuncio no va al
// conjunto donde ya está. Un conjunto sin destino va a su misma campaña.
func loadDuplicate(ctx context.Context, r ports.MetaReader, level domain.BudgetLevel, sourceID, destID string) (duplicatePlan, error) {
	const op = "app.ProposeDuplicate"
	if err := validateDuplicate(level, sourceID, destID); err != nil {
		return duplicatePlan{}, domain.NewError(domain.KindInvalidInput, op, err)
	}
	if level == domain.LevelAd {
		return loadAdCopy(ctx, r, sourceID, destID)
	}
	return loadAdSetCopy(ctx, r, sourceID, destID)
}

func loadAdCopy(ctx context.Context, r ports.MetaReader, adID, destID string) (duplicatePlan, error) {
	const op = "app.ProposeDuplicate"
	ad, err := r.GetAd(ctx, adID)
	if err != nil {
		return duplicatePlan{}, err
	}
	if ad.ID != adID || ad.AdSetID == "" || ad.CampaignID == "" {
		return duplicatePlan{}, wrongEntity(adID)
	}
	if !ad.Editable() {
		return duplicatePlan{}, domain.NewError(domain.KindInvalidInput, op, domain.ErrNotEditable)
	}
	if destID == ad.AdSetID {
		return duplicatePlan{}, domain.NewError(domain.KindInvalidInput, op, domain.ErrSameDestination)
	}
	set, err := r.GetAdSet(ctx, destID)
	if err != nil {
		return duplicatePlan{}, err
	}
	if set.ID != destID || set.CampaignID == "" {
		return duplicatePlan{}, wrongEntity(destID)
	}
	if !set.Editable() {
		return duplicatePlan{}, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("conjunto destino: %w", domain.ErrNotEditable))
	}
	return duplicatePlan{Level: domain.LevelAd, SourceID: ad.ID, SourceName: ad.Name, SourceParentID: ad.AdSetID,
		CampaignID: ad.CampaignID, DestID: set.ID, DestName: set.Name}, nil
}

func loadAdSetCopy(ctx context.Context, r ports.MetaReader, adSetID, destID string) (duplicatePlan, error) {
	const op = "app.ProposeDuplicate"
	set, err := r.GetAdSet(ctx, adSetID)
	if err != nil {
		return duplicatePlan{}, err
	}
	if set.ID != adSetID || set.CampaignID == "" {
		return duplicatePlan{}, wrongEntity(adSetID)
	}
	if !set.Editable() {
		return duplicatePlan{}, domain.NewError(domain.KindInvalidInput, op, domain.ErrNotEditable)
	}
	if destID == "" {
		destID = set.CampaignID
	}
	campaign, err := r.GetCampaign(ctx, destID)
	if err != nil {
		return duplicatePlan{}, err
	}
	if campaign.ID != destID {
		return duplicatePlan{}, wrongEntity(destID)
	}
	if !campaign.Editable() {
		return duplicatePlan{}, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("campaña destino: %w", domain.ErrNotEditable))
	}
	return duplicatePlan{Level: domain.LevelAdSet, SourceID: set.ID, SourceName: set.Name, SourceParentID: set.CampaignID,
		CampaignID: set.CampaignID, DestID: campaign.ID, DestName: campaign.Name}, nil
}

func validateDuplicate(level domain.BudgetLevel, sourceID, destID string) error {
	switch {
	case level != domain.LevelAd && level != domain.LevelAdSet:
		return fmt.Errorf("se duplica un anuncio (ad) o un conjunto (adset), no %q", level)
	case !domain.ValidMetaID(sourceID):
		return fmt.Errorf("el id a copiar tiene que ser un número de Meta: %q", sourceID)
	case level == domain.LevelAd && destID == "":
		return fmt.Errorf("para copiar un anuncio hace falta el conjunto destino")
	case destID != "" && !domain.ValidMetaID(destID):
		return fmt.Errorf("el destino tiene que ser un id de Meta: %q", destID)
	}
	return nil
}

// ProposeDuplicate arma (sin aplicar) la copia de un anuncio o de un conjunto.
// Es de sólo lectura: no toca Meta.
type ProposeDuplicate struct {
	reader ports.MetaReader
	store  ProposalStore
	now    func() time.Time
	ttl    time.Duration
}

// NewProposeDuplicate construye el caso de uso con reloj real y TTL default.
func NewProposeDuplicate(reader ports.MetaReader, store ProposalStore) *ProposeDuplicate {
	return &ProposeDuplicate{reader: reader, store: store, now: time.Now, ttl: defaultProposalTTL}
}

// Execute arma la propuesta. destID es el conjunto destino (anuncio) o la
// campaña destino (conjunto; vacío = la misma campaña).
func (uc *ProposeDuplicate) Execute(ctx context.Context, level domain.BudgetLevel, sourceID, destID string) (domain.Proposal, error) {
	plan, err := loadDuplicate(ctx, uc.reader, level, sourceID, destID)
	if err != nil {
		return domain.Proposal{}, err
	}
	now := uc.now()
	p := domain.Proposal{
		ID: newProposalID(), Kind: domain.ProposalDuplicate, CampaignID: plan.CampaignID,
		Level: plan.Level, EntityID: plan.SourceID, EntityName: plan.SourceName, Field: "copia",
		Before: plan.SourceParentID, After: plan.DestID, CreatedAt: now, ExpiresAt: now.Add(uc.ttl),
		Duplicate: &domain.DuplicateDraft{Level: plan.Level, SourceParentID: plan.SourceParentID,
			DestID: plan.DestID, DestName: plan.DestName},
	}
	uc.store.Save(p)
	return p, nil
}

// applyDuplicate relee origen y destino antes de copiar: si alguno se archivó
// o el anuncio cambió de conjunto, no se copia.
func (uc *ConfirmProposal) applyDuplicate(ctx context.Context, p domain.Proposal) (string, error) {
	const op = "app.ConfirmProposal"
	d := p.Duplicate
	if d == nil {
		return "", domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("la propuesta no trae la copia"))
	}
	plan, err := loadDuplicate(ctx, uc.reader, d.Level, p.TargetID(), d.DestID)
	if err != nil {
		if domain.KindOf(err) == domain.KindInvalidInput {
			return "", err
		}
		return "", notWritten(err)
	}
	if plan.SourceParentID != d.SourceParentID {
		return "", domain.NewError(domain.KindInvalidInput, op, domain.ErrDuplicateDrifted)
	}
	copyFn := uc.writer.CopyAdSet
	if d.Level == domain.LevelAd {
		copyFn = uc.writer.CopyAd
	}
	id, err := copyFn(ctx, plan.SourceID, plan.DestID)
	if err != nil && !definitelyNotApplied(err) {
		// Copiar no es idempotente: si se reintenta sin mirar, quedan dos.
		return "", domain.NewError(domain.KindOf(err), op, fmt.Errorf("%w: %w", domain.ErrCopyUncertain, err))
	}
	return id, err
}
