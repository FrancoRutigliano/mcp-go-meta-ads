package campaignapp

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
)

// ProductCard es un producto como sale en el mail.
type ProductCard struct {
	ID       int64
	Name     string
	Price    string // en pesos, con el precio de oferta si tiene
	ImageURL string
	URL      string
	Sellable bool // publicado y con stock
}

func cardOf(p store.Product) ProductCard {
	c := ProductCard{ID: p.ID, Name: p.Name, ImageURL: p.ImageURL, URL: p.URL, Sellable: p.Sellable()}
	for _, v := range p.Variants {
		if v.Stock != nil && *v.Stock <= 0 {
			continue
		}
		price := v.Price
		if v.PromotionalPrice != nil && v.PromotionalPrice.Cents > 0 && v.PromotionalPrice.Cents < price.Cents {
			price = *v.PromotionalPrice
		}
		c.Price = price.PesosText()
		break
	}
	return c
}

// productIDs son los productos de todas las versiones, sin repetir.
func productIDs(c mailcampaign.Campaign) []int64 {
	var ids []int64
	for _, v := range c.Versions {
		for _, id := range v.ProductIDs {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// loadProducts lee los productos de la campaña tal como están hoy.
func (s *Service) loadProducts(ctx context.Context, c mailcampaign.Campaign) (map[int64]ProductCard, error) {
	out := map[int64]ProductCard{}
	for _, id := range productIDs(c) {
		p, err := s.d.Products.GetProduct(ctx, id)
		if domain.KindOf(err) == domain.KindNotFound {
			out[id] = ProductCard{ID: id}
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("leer el producto %d: %w", id, err)
		}
		out[id] = cardOf(p)
	}
	return out, nil
}

// sellableProducts exige que todos los productos existan, estén publicados
// y tengan stock: nunca se promociona un producto sin stock (CLAUDE.md).
func (s *Service) sellableProducts(ctx context.Context, c mailcampaign.Campaign) (map[int64]ProductCard, error) {
	const op = "campaignapp.sellableProducts"
	cards, err := s.loadProducts(ctx, c)
	if err != nil {
		return nil, err
	}
	for _, id := range productIDs(c) {
		if card := cards[id]; !card.Sellable {
			name := card.Name
			if name == "" {
				name = "que no existe"
			}
			return nil, invalid(op, fmt.Errorf("%w: el producto %d (%s) no está publicado o no tiene stock", mailcampaign.ErrOutOfStock, id, name))
		}
	}
	return cards, nil
}

// cardsFor son los productos de la versión que hoy se pueden mostrar; ok es
// false si la versión lleva productos y ninguno tiene stock.
func cardsFor(v mailcampaign.Version, all map[int64]ProductCard) (cards []ProductCard, ok bool) {
	for _, id := range v.ProductIDs {
		if c := all[id]; c.Sellable {
			cards = append(cards, c)
		}
	}
	return cards, len(v.ProductIDs) == 0 || len(cards) > 0
}

// tracked agrega la marca de la campaña y de la mitad a un link de la
// tienda (utm_*), para saber qué versión trajo cada clic y cada venta. Los
// links a otros sitios no se tocan.
func (s *Service) tracked(raw string, campaignID int64, label string) string {
	u, err := url.Parse(raw)
	if err != nil || !slices.Contains(s.cfg.AllowedHosts, strings.ToLower(u.Hostname())) {
		return raw
	}
	q := u.Query()
	q.Set("utm_source", "mashats-mail")
	q.Set("utm_medium", "email")
	q.Set("utm_campaign", "campana-"+strconv.FormatInt(campaignID, 10))
	q.Set("utm_content", label)
	u.RawQuery = q.Encode()
	return u.String()
}
