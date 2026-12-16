package tiendanube

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// paidOrderDTO toma del pedido sólo lo que necesita el mail post compra
// (DECISIONES.md #60): el contacto, si aceptó novedades, cuándo se pagó y los
// productos con foto. Ni dirección, ni teléfono, ni documento.
type paidOrderDTO struct {
	ID            int64  `json:"id"`
	Number        int64  `json:"number"`
	ContactEmail  string `json:"contact_email"`
	ContactName   string `json:"contact_name"`
	Status        string `json:"status"`
	PaymentStatus string `json:"payment_status"`
	PaidAt        string `json:"paid_at"`
	Total         string `json:"total"`
	Customer      *struct {
		AcceptsMarketing bool `json:"accepts_marketing"`
	} `json:"customer"`
	Products []struct {
		ProductID     int64    `json:"product_id"`
		VariantID     int64    `json:"variant_id"`
		Name          string   `json:"name"`
		Quantity      int      `json:"quantity"`
		Price         string   `json:"price"`
		VariantValues []string `json:"variant_values"`
		Image         *struct {
			Src string `json:"src"`
		} `json:"image"`
	} `json:"products"`
}

// ListPaidOrders devuelve los pedidos pagados creados desde since.
func (c *Client) ListPaidOrders(ctx context.Context, since time.Time) ([]purchasemail.Order, error) {
	const op = "tiendanube.ListPaidOrders"
	params := url.Values{}
	params.Set("created_at_min", since.Format(time.RFC3339))
	params.Set("payment_status", "paid")
	dtos, err := pages[paidOrderDTO](ctx, c, op, "/orders", params)
	if err != nil {
		return nil, err
	}
	out := make([]purchasemail.Order, 0, len(dtos))
	seen := make(map[int64]bool, len(dtos))
	for _, d := range dtos {
		// Un pedido cancelado puede seguir figurando como pagado.
		if seen[d.ID] || d.PaymentStatus != "paid" || d.Status == "cancelled" {
			continue
		}
		seen[d.ID] = true
		o, err := d.toDomain()
		if err != nil {
			return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("pedido %d: %w", d.ID, err))
		}
		out = append(out, o)
	}
	return out, nil
}

func (d paidOrderDTO) toDomain() (purchasemail.Order, error) {
	o := purchasemail.Order{
		ID: d.ID, Number: d.Number, ContactEmail: strings.TrimSpace(d.ContactEmail), ContactName: strings.TrimSpace(d.ContactName),
		AcceptsMarketing: d.Customer != nil && d.Customer.AcceptsMarketing,
	}
	if strings.TrimSpace(d.PaidAt) != "" {
		paid, err := parseCheckoutTime(d.PaidAt)
		if err != nil {
			return purchasemail.Order{}, err
		}
		o.PaidAt = paid
	}
	var err error
	if o.Total, err = checkoutAmount(d.Total); err != nil {
		return purchasemail.Order{}, err
	}
	for _, p := range d.Products {
		price, err := checkoutAmount(p.Price)
		if err != nil {
			return purchasemail.Order{}, err
		}
		item := recovery.Item{
			ProductID: p.ProductID, VariantID: p.VariantID, Name: strings.TrimSpace(p.Name), Quantity: p.Quantity, Price: price,
			Variant: variantLabel(p.VariantValues),
		}
		if p.Image != nil {
			item.ImageURL = httpsURL(p.Image.Src)
		}
		o.Items = append(o.Items, item)
	}
	return o, nil
}
