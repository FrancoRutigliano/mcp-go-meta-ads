package tiendanube

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
)

// i18n es un texto con traducciones ({"es": "..."}).
type i18n map[string]string

func (t i18n) text() string {
	if s := t["es"]; s != "" {
		return s
	}
	for _, lang := range []string{"pt", "en"} {
		if s := t[lang]; s != "" {
			return s
		}
	}
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if t[k] != "" {
			return t[k]
		}
	}
	return ""
}

type productDTO struct {
	ID           int64  `json:"id"`
	Name         i18n   `json:"name"`
	Published    bool   `json:"published"`
	CanonicalURL string `json:"canonical_url"`
	Images       []struct {
		Src string `json:"src"`
	} `json:"images"`
	Categories []struct {
		Name i18n `json:"name"`
	} `json:"categories"`
	Variants []variantDTO `json:"variants"`
}

type variantDTO struct {
	ID               int64   `json:"id"`
	SKU              *string `json:"sku"`
	Values           []i18n  `json:"values"`
	Price            string  `json:"price"`
	PromotionalPrice *string `json:"promotional_price"`
	StockManagement  bool    `json:"stock_management"`
	Stock            *int    `json:"stock"`
	Cost             *string `json:"cost"`
}

// ListProducts devuelve todos los productos de la tienda.
func (c *Client) ListProducts(ctx context.Context) ([]store.Product, error) {
	const op = "tiendanube.ListProducts"
	dtos, err := pages[productDTO](ctx, c, op, "/products", nil)
	if err != nil {
		return nil, err
	}
	out := make([]store.Product, 0, len(dtos))
	for _, d := range dtos {
		p, err := d.toDomain()
		if err != nil {
			return nil, domain.NewError(domain.KindUpstream, op, err)
		}
		out = append(out, p)
	}
	return out, nil
}

// GetProduct devuelve un producto por id.
func (c *Client) GetProduct(ctx context.Context, id int64) (store.Product, error) {
	const op = "tiendanube.GetProduct"
	var d productDTO
	if err := c.get(ctx, op, "/products/"+strconv.FormatInt(id, 10), nil, &d); err != nil {
		if errors.Is(err, errLastPage) {
			return store.Product{}, domain.NewError(domain.KindNotFound, op, err)
		}
		return store.Product{}, err
	}
	p, err := d.toDomain()
	if err != nil {
		return store.Product{}, domain.NewError(domain.KindUpstream, op, err)
	}
	return p, nil
}

func (d productDTO) toDomain() (store.Product, error) {
	p := store.Product{ID: d.ID, Name: d.Name.text(), Published: d.Published, URL: d.CanonicalURL}
	if len(d.Images) > 0 {
		p.ImageURL = d.Images[0].Src
	}
	for _, cat := range d.Categories {
		p.Categories = append(p.Categories, cat.Name.text())
	}
	for _, vd := range d.Variants {
		v, err := vd.toDomain()
		if err != nil {
			return store.Product{}, fmt.Errorf("producto %d: %w", d.ID, err)
		}
		p.Variants = append(p.Variants, v)
	}
	return p, nil
}

func (d variantDTO) toDomain() (store.Variant, error) {
	price, err := store.ParseAmount(d.Price)
	if err != nil {
		return store.Variant{}, fmt.Errorf("variante %d, precio: %w", d.ID, err)
	}
	v := store.Variant{ID: d.ID, Price: price}
	if d.SKU != nil {
		v.SKU = *d.SKU
	}
	for _, val := range d.Values {
		v.Values = append(v.Values, val.text())
	}
	if v.PromotionalPrice, err = optionalAmount(d.PromotionalPrice); err != nil {
		return store.Variant{}, fmt.Errorf("variante %d, precio promocional: %w", d.ID, err)
	}
	if v.Cost, err = optionalAmount(d.Cost); err != nil {
		return store.Variant{}, fmt.Errorf("variante %d, costo: %w", d.ID, err)
	}
	// Sin control de stock, la variante siempre está disponible (Stock nil).
	if d.StockManagement && d.Stock != nil {
		s := *d.Stock
		v.Stock = &s
	}
	return v, nil
}

func optionalAmount(raw *string) (*domain.Money, error) {
	if raw == nil || *raw == "" {
		return nil, nil
	}
	m, err := store.ParseAmount(*raw)
	if err != nil {
		return nil, err
	}
	return &m, nil
}
