package tiendanube

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
)

// checkoutDTO toma del carrito sólo lo que necesita el mail de recuperación:
// contacto, productos, total, link y fechas. Ni dirección, ni teléfono, ni
// documento.
type checkoutDTO struct {
	ID                   int64           `json:"id"`
	ContactName          string          `json:"contact_name"`
	ContactEmail         string          `json:"contact_email"`
	Total                string          `json:"total"`
	AbandonedCheckoutURL string          `json:"abandoned_checkout_url"`
	CreatedAt            string          `json:"created_at"`
	CompletedAt          json.RawMessage `json:"completed_at"`
	WasNotified          bool            `json:"was_notified"`
	Products             []struct {
		ProductID int64  `json:"product_id"`
		VariantID int64  `json:"variant_id"`
		Name      string `json:"name"`
		Quantity  int    `json:"quantity"`
		Price     string `json:"price"`
	} `json:"products"`
}

// checkoutTimeLayouts: los carritos traen +00:00 y los pedidos +0000.
var checkoutTimeLayouts = []string{time.RFC3339, tnTime}

// ListAbandonedCheckouts devuelve los carritos creados desde since. La API no
// filtra por fecha (y no da carritos de más de 30 días): se recorren todas
// las páginas y se filtra acá.
func (c *Client) ListAbandonedCheckouts(ctx context.Context, since time.Time) ([]recovery.Checkout, error) {
	const op = "tiendanube.ListAbandonedCheckouts"
	dtos, err := pages[checkoutDTO](ctx, c, op, "/checkouts", nil)
	if err != nil {
		return nil, err
	}
	out := make([]recovery.Checkout, 0, len(dtos))
	seen := make(map[int64]bool, len(dtos))
	for _, d := range dtos {
		if seen[d.ID] {
			continue // un carrito nuevo durante la lectura corre las páginas
		}
		seen[d.ID] = true
		co, err := d.toDomain()
		if err != nil {
			return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("carrito %d: %w", d.ID, err))
		}
		if !co.CreatedAt.Before(since) {
			out = append(out, co)
		}
	}
	return out, nil
}

// GetCheckout lee un carrito. Se usa justo antes de mandar el mail, para no
// escribirle a quien ya compró.
func (c *Client) GetCheckout(ctx context.Context, id int64) (recovery.Checkout, error) {
	const op = "tiendanube.GetCheckout"
	var d checkoutDTO
	if err := c.get(ctx, op, "/checkouts/"+strconv.FormatInt(id, 10), nil, &d); err != nil {
		return recovery.Checkout{}, err
	}
	co, err := d.toDomain()
	if err != nil {
		return recovery.Checkout{}, domain.NewError(domain.KindUpstream, op, fmt.Errorf("carrito %d: %w", id, err))
	}
	return co, nil
}

// AssignCoupon le pone el cupón al carrito (POST /checkouts/{id}/coupon).
// Necesita el permiso write_orders.
func (c *Client) AssignCoupon(ctx context.Context, checkoutID, couponID int64) error {
	const op = "tiendanube.AssignCoupon"
	var ignored json.RawMessage
	path := "/checkouts/" + strconv.FormatInt(checkoutID, 10) + "/coupon"
	return c.post(ctx, op, path, map[string]int64{"coupon_id": couponID}, &ignored)
}

func (d checkoutDTO) toDomain() (recovery.Checkout, error) {
	created, err := parseCheckoutTime(d.CreatedAt)
	if err != nil {
		return recovery.Checkout{}, err
	}
	completed, err := parseCompletedAt(d.CompletedAt)
	if err != nil {
		return recovery.Checkout{}, err
	}
	co := recovery.Checkout{
		ID: d.ID, ContactName: strings.TrimSpace(d.ContactName), ContactEmail: strings.TrimSpace(d.ContactEmail),
		RecoveryURL: strings.TrimSpace(d.AbandonedCheckoutURL), CreatedAt: created, CompletedAt: completed,
		NotifiedByStore: d.WasNotified,
	}
	if d.Total != "" {
		if co.Total, err = store.ParseAmount(d.Total); err != nil {
			return recovery.Checkout{}, err
		}
	}
	for _, p := range d.Products {
		var price domain.Money
		if p.Price != "" {
			if price, err = store.ParseAmount(p.Price); err != nil {
				return recovery.Checkout{}, err
			}
		}
		co.Items = append(co.Items, recovery.Item{
			ProductID: p.ProductID, VariantID: p.VariantID, Name: p.Name, Quantity: p.Quantity, Price: price,
		})
	}
	return co, nil
}

func parseCheckoutTime(raw string) (time.Time, error) {
	for _, layout := range checkoutTimeLayouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("fecha %q ilegible", raw)
}

// parseCompletedAt acepta null, una fecha o el objeto {"date": "..."} que
// Tiendanube usa en algunas respuestas.
func parseCompletedAt(raw json.RawMessage) (*time.Time, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) || bytes.Equal(raw, []byte(`""`)) {
		return nil, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		var obj struct {
			Date string `json:"date"`
		}
		if err := json.Unmarshal(raw, &obj); err != nil || obj.Date == "" {
			return nil, fmt.Errorf("completed_at %s ilegible", raw)
		}
		s = obj.Date
	}
	t, err := parseCompletedString(s)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func parseCompletedString(s string) (time.Time, error) {
	if t, err := parseCheckoutTime(s); err == nil {
		return t, nil
	}
	// Formato del objeto: "2026-12-15 00:22:45.000000", en UTC.
	t, err := time.Parse("2006-01-02 15:04:05.000000", s)
	if err != nil {
		return time.Time{}, fmt.Errorf("completed_at %q ilegible", s)
	}
	return t.UTC(), nil
}
