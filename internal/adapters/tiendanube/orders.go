package tiendanube

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
)

// orderDTO toma sólo los campos de venta: los datos personales del cliente
// (nombre, email, dirección, teléfono) no se leen.
type orderDTO struct {
	ID             int64  `json:"id"`
	Number         int64  `json:"number"`
	CreatedAt      string `json:"created_at"`
	Status         string `json:"status"`
	PaymentStatus  string `json:"payment_status"`
	Total          string `json:"total"`
	Subtotal       string `json:"subtotal"`
	Discount       string `json:"discount"`
	ShippingCost   string `json:"shipping_cost_customer"`
	Gateway        string `json:"gateway"`
	PaymentDetails struct {
		Method string `json:"method"`
	} `json:"payment_details"`
	LandingURL    string `json:"landing_url"`
	CustomerVisit struct {
		LandingPage string             `json:"landing_page"`
		UTM         map[string]*string `json:"utm_parameters"`
	} `json:"customer_visit"`
	Products []struct {
		ProductID int64  `json:"product_id"`
		VariantID int64  `json:"variant_id"`
		Name      string `json:"name"`
		Quantity  int    `json:"quantity"`
		Price     string `json:"price"`
	} `json:"products"`
}

// tnTime es el formato de fecha de Tiendanube (2026-11-30T14:00:35+0000).
const tnTime = "2006-01-02T15:04:05-0700"

// ListOrders devuelve los pedidos creados entre since y until. status es any,
// open, closed o cancelled.
func (c *Client) ListOrders(ctx context.Context, since, until time.Time, status string) ([]store.Order, error) {
	const op = "tiendanube.ListOrders"
	params := url.Values{}
	params.Set("created_at_min", since.Format(time.RFC3339))
	params.Set("created_at_max", until.Format(time.RFC3339))
	params.Set("status", status)
	dtos, err := pages[orderDTO](ctx, c, op, "/orders", params)
	if err != nil {
		return nil, err
	}
	out := make([]store.Order, 0, len(dtos))
	seen := make(map[int64]bool, len(dtos))
	for _, d := range dtos {
		// Un pedido nuevo durante la lectura corre las páginas y repite filas.
		if seen[d.ID] {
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

func (d orderDTO) toDomain() (store.Order, error) {
	created, err := time.Parse(tnTime, d.CreatedAt)
	if err != nil {
		return store.Order{}, fmt.Errorf("fecha %q: %w", d.CreatedAt, err)
	}
	o := store.Order{
		ID: d.ID, Number: d.Number, CreatedAt: created.UTC(), Status: d.Status, PaymentStatus: d.PaymentStatus,
		Gateway: d.Gateway, PaymentMethod: d.PaymentDetails.Method, UTM: map[string]string{},
	}
	amounts := []struct {
		raw string
		dst *domain.Money
	}{{d.Total, &o.Total}, {d.Subtotal, &o.Subtotal}, {d.Discount, &o.Discount}, {d.ShippingCost, &o.ShippingCost}}
	for _, a := range amounts {
		if a.raw == "" {
			continue
		}
		if *a.dst, err = store.ParseAmount(a.raw); err != nil {
			return store.Order{}, err
		}
	}
	for k, v := range d.CustomerVisit.UTM {
		if v != nil && *v != "" {
			o.UTM[k] = *v
		}
	}
	landing := d.CustomerVisit.LandingPage
	if landing == "" {
		landing = d.LandingURL
	}
	o.Origin = store.Origin(landing, o.UTM)
	o.LandingPage = store.StripQuery(landing)
	for _, p := range d.Products {
		var price domain.Money
		if p.Price != "" {
			if price, err = store.ParseAmount(p.Price); err != nil {
				return store.Order{}, err
			}
		}
		o.Items = append(o.Items, store.OrderItem{
			ProductID: p.ProductID, VariantID: p.VariantID, Name: p.Name, Quantity: p.Quantity, Price: price,
		})
	}
	return o, nil
}
