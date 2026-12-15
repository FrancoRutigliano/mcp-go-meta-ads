package app

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// ProposeCopyChange arma, sin efecto, el cambio de texto de un anuncio: el
// principal, el título o los dos. Se aplica con un creativo nuevo igual al
// actual (DECISIONES.md #45).
type ProposeCopyChange struct {
	reader ports.MetaReader
	store  ProposalStore
	now    func() time.Time
	ttl    time.Duration
}

// NewProposeCopyChange construye el caso de uso con reloj real y TTL default.
func NewProposeCopyChange(reader ports.MetaReader, store ProposalStore) *ProposeCopyChange {
	return &ProposeCopyChange{reader: reader, store: store, now: time.Now, ttl: defaultProposalTTL}
}

// Execute valida el texto, lee el anuncio y guarda la propuesta.
func (uc *ProposeCopyChange) Execute(ctx context.Context, adID string, change domain.CopyChange) (domain.Proposal, error) {
	change = change.Normalize()
	current, err := loadAdText(ctx, uc.reader, adID, change)
	if err != nil {
		return domain.Proposal{}, err
	}
	now := uc.now()
	ad := current.Ad
	p := domain.Proposal{
		ID: newProposalID(), Kind: domain.ProposalCopyChange, CampaignID: ad.CampaignID, Level: domain.LevelAd,
		EntityID: ad.ID, EntityName: ad.Name, Field: "texto",
		Before: firstOr(current.PrimaryTexts, firstOr(current.Headlines, "")), After: changedText(change),
		CreatedAt: now, ExpiresAt: now.Add(uc.ttl),
		CopyChange: &domain.CopyDraft{Change: change, CreativeID: current.CreativeID, Before: current},
	}
	uc.store.Save(p)
	return p, nil
}

// loadAdText lee el anuncio y verifica que el cambio tenga sentido: el texto es
// válido, el anuncio no está archivado, su texto es propio del creativo y el
// cambio cambia algo. Se usa al proponer y otra vez al confirmar.
func loadAdText(ctx context.Context, r ports.MetaReader, adID string, change domain.CopyChange) (domain.AdCopy, error) {
	const op = "app.ProposeCopyChange"
	if !domain.ValidMetaID(adID) {
		return domain.AdCopy{}, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("el id del anuncio tiene que ser un número de Meta: %q", adID))
	}
	if err := change.Validate(); err != nil {
		return domain.AdCopy{}, domain.NewError(domain.KindInvalidInput, op, err)
	}
	current, err := r.GetAdCopy(ctx, adID)
	if err != nil {
		return domain.AdCopy{}, err
	}
	if current.Ad.ID != adID || current.Ad.AdSetID == "" {
		return domain.AdCopy{}, wrongEntity(adID)
	}
	switch {
	case !current.Ad.Editable():
		return domain.AdCopy{}, domain.NewError(domain.KindInvalidInput, op, domain.ErrNotEditable)
	case !current.TextEditable:
		return domain.AdCopy{}, domain.NewError(domain.KindInvalidInput, op, domain.ErrCopyNotEditable)
	case changesNothing(current, change):
		return domain.AdCopy{}, domain.NewError(domain.KindInvalidInput, op, domain.ErrCopyUnchanged)
	}
	return current, nil
}

// changesNothing: cada texto pedido ya es el único que tiene el anuncio.
func changesNothing(current domain.AdCopy, c domain.CopyChange) bool {
	same := func(text string, now []string) bool {
		return text == "" || slices.Equal(now, []string{text})
	}
	return same(c.PrimaryText, current.PrimaryTexts) && same(c.Headline, current.Headlines)
}

func changedText(c domain.CopyChange) string {
	if c.PrimaryText != "" {
		return c.PrimaryText
	}
	return c.Headline
}

func firstOr(xs []string, fallback string) string {
	if len(xs) > 0 {
		return xs[0]
	}
	return fallback
}

// applyCopyChange relee el anuncio: si su creativo cambió desde la propuesta,
// no se toca. Si no, le pone el texto nuevo y devuelve el creativo creado.
func (uc *ConfirmProposal) applyCopyChange(ctx context.Context, p domain.Proposal) (string, error) {
	const op = "app.ConfirmProposal"
	d := p.CopyChange
	if d == nil {
		return "", domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("la propuesta no trae el texto"))
	}
	current, err := loadAdText(ctx, uc.reader, p.TargetID(), d.Change)
	if err != nil {
		if domain.KindOf(err) == domain.KindInvalidInput {
			return "", err
		}
		return "", notWritten(err)
	}
	if current.CreativeID != d.CreativeID {
		return "", domain.NewError(domain.KindInvalidInput, op, domain.ErrCopyDrifted)
	}
	return uc.writer.UpdateAdCopy(ctx, p.TargetID(), d.Change)
}
