package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// ProductReader lee un producto de la tienda (lo implementa storeapp.Service).
type ProductReader interface {
	Product(ctx context.Context, id int64) (store.Product, error)
}

// ObjectStat dice si un archivo está en el bucket.
type ObjectStat interface {
	Stat(ctx context.Context, key string) (creative.Object, error)
}

// ProposeNewAd arma, sin efecto, un anuncio nuevo en un conjunto con un
// archivo del bucket o la foto del producto. Nace pausado (DECISIONES.md #49).
type ProposeNewAd struct {
	reader   ports.MetaReader
	store    ProposalStore
	products ProductReader
	objects  ObjectStat // nil = sin bucket: sólo la foto del producto
	now      func() time.Time
	ttl      time.Duration
}

// NewProposeNewAd construye el caso de uso. objects puede ser nil.
func NewProposeNewAd(reader ports.MetaReader, store ProposalStore, products ProductReader, objects ObjectStat) *ProposeNewAd {
	return &ProposeNewAd{reader: reader, store: store, products: products, objects: objects, now: time.Now, ttl: defaultProposalTTL}
}

// Execute valida el pedido, lee el conjunto, el producto y el archivo, y
// guarda la propuesta.
func (uc *ProposeNewAd) Execute(ctx context.Context, req domain.NewAdRequest) (domain.Proposal, error) {
	draft, err := loadNewAdDraft(ctx, uc.reader, uc.products, uc.objects, req)
	if err != nil {
		return domain.Proposal{}, err
	}
	now := uc.now()
	p := domain.Proposal{
		ID: newProposalID(), Kind: domain.ProposalNewAd, CampaignID: draft.CampaignID, Level: domain.LevelAdSet,
		EntityID: draft.Request.AdSetID, EntityName: draft.AdSetName, Field: "anuncio nuevo",
		After: draft.AdName(), CreatedAt: now, ExpiresAt: now.Add(uc.ttl), NewAd: &draft,
	}
	uc.store.Save(p)
	return p, nil
}

// loadNewAdDraft revisa que el conjunto exista y se pueda editar, que el
// producto esté publicado y con stock, y que el archivo esté en el bucket.
// Completa el link con el del producto.
func loadNewAdDraft(ctx context.Context, r ports.MetaReader, products ProductReader, objects ObjectStat,
	req domain.NewAdRequest) (domain.NewAdDraft, error) {
	const op = "app.ProposeNewAd"
	req = req.Normalize()
	if err := req.Validate(); err != nil {
		return domain.NewAdDraft{}, domain.NewError(domain.KindInvalidInput, op, err)
	}
	adSet, err := r.GetAdSet(ctx, req.AdSetID)
	if err != nil {
		return domain.NewAdDraft{}, err
	}
	if adSet.ID != req.AdSetID {
		return domain.NewAdDraft{}, wrongEntity(req.AdSetID)
	}
	if !adSet.Editable() {
		return domain.NewAdDraft{}, domain.NewError(domain.KindInvalidInput, op, domain.ErrNotEditable)
	}
	product, err := products.Product(ctx, req.ProductID)
	if err != nil {
		return domain.NewAdDraft{}, err
	}
	if !product.Sellable() {
		return domain.NewAdDraft{}, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("%w (%s)", domain.ErrProductNotSellable, product.Name))
	}
	if req.Link == "" {
		req.Link = httpsURL(product.URL)
		if err := req.Validate(); err != nil || req.Link == "" {
			return domain.NewAdDraft{}, domain.NewError(domain.KindInvalidInput, op,
				fmt.Errorf("%w: el producto no tiene un link https; pasá link_url", domain.ErrInvalidNewAd))
		}
	}
	draft := domain.NewAdDraft{Request: req, Kind: domain.MediaImage, ProductName: product.Name,
		ProductImageURL: httpsURL(product.ImageURL), AdSetName: adSet.Name, CampaignID: adSet.CampaignID}
	if err := checkMedia(ctx, objects, &draft); err != nil {
		return domain.NewAdDraft{}, domain.NewError(domain.KindInvalidInput, op, err)
	}
	return draft, nil
}

// checkMedia confirma que exista lo que va en el anuncio: la foto del
// producto, o el archivo del bucket (un video necesita además la foto del
// producto como miniatura).
func checkMedia(ctx context.Context, objects ObjectStat, d *domain.NewAdDraft) error {
	key := d.Request.Media
	if key == domain.MediaFromStore {
		if d.ProductImageURL == "" {
			return domain.ErrNoProductImage
		}
		return nil
	}
	if objects == nil {
		return fmt.Errorf("%w: el bucket no está conectado; usá la foto del producto", domain.ErrInvalidNewAd)
	}
	if err := creative.ValidateKey(key); err != nil {
		return err
	}
	kind, err := domain.MediaKindOf(key)
	if err != nil {
		return err
	}
	if _, err := objects.Stat(ctx, key); err != nil {
		if errors.Is(err, creative.ErrNotFound) {
			return err
		}
		return fmt.Errorf("no se pudo leer el archivo del bucket: %w", err)
	}
	if kind == domain.MediaVideo && d.ProductImageURL == "" {
		return fmt.Errorf("%w (se usa de miniatura del video)", domain.ErrNoProductImage)
	}
	d.Kind = kind
	return nil
}

// httpsURL completa las URL sin esquema de Tiendanube ("//cdn...") y descarta
// las que no son https.
func httpsURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	if !strings.HasPrefix(raw, "https://") {
		return ""
	}
	return raw
}
