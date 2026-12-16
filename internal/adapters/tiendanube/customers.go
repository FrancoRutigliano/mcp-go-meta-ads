package tiendanube

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/customer"
)

const (
	// syncMaxPages acota la copia diaria: 250 páginas de 200 son 50.000
	// clientes o pedidos. Pasado eso la copia falla en vez de quedar a medias.
	syncMaxPages = 250
	// syncRetries son los reintentos de una página frenada por Tiendanube.
	syncRetries = 3
	// customerFields pide a Tiendanube sólo lo que se guarda del cliente: sin
	// dirección, teléfono ni documento (DECISIONES.md #61). purchaseFields
	// achica el pedido, pero Tiendanube no deja elegir campos adentro de
	// "customer": ese objeto llega entero y sólo se lee su id.
	customerFields = "id,name,email,accepts_marketing,created_at"
	purchaseFields = "id,customer,paid_at,payment_status,status,total"
)

type customerDTO struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	Email            string `json:"email"`
	AcceptsMarketing bool   `json:"accepts_marketing"`
	CreatedAt        string `json:"created_at"`
}

// purchaseDTO sólo decodifica el id del cliente: el resto del objeto que
// Tiendanube manda adentro del pedido no se lee ni se guarda.
type purchaseDTO struct {
	ID            int64  `json:"id"`
	Status        string `json:"status"`
	PaymentStatus string `json:"payment_status"`
	PaidAt        string `json:"paid_at"`
	Total         string `json:"total"`
	Customer      *struct {
		ID int64 `json:"id"`
	} `json:"customer"`
}

// ListCustomers trae todos los clientes de la tienda.
func (c *Client) ListCustomers(ctx context.Context) ([]customer.Customer, error) {
	const op = "tiendanube.ListCustomers"
	params := url.Values{}
	params.Set("fields", customerFields)
	dtos, err := pagesUpTo[customerDTO](ctx, c, op, "/customers", params, syncMaxPages, syncRetries)
	if err != nil {
		return nil, err
	}
	out := make([]customer.Customer, 0, len(dtos))
	for _, d := range dtos {
		created, err := parseOptionalTime(d.CreatedAt)
		if err != nil {
			return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("cliente %d: %w", d.ID, err))
		}
		out = append(out, customer.Customer{
			ID: d.ID, Name: d.Name, Email: d.Email, AcceptsMarketing: d.AcceptsMarketing, CreatedAt: created,
		})
	}
	return out, nil
}

// ListPurchases trae todos los pedidos pagados y no cancelados que tienen
// cliente. Los de invitados no sirven para el resumen por cliente.
func (c *Client) ListPurchases(ctx context.Context) ([]customer.Purchase, error) {
	const op = "tiendanube.ListPurchases"
	params := url.Values{}
	params.Set("payment_status", "paid")
	params.Set("fields", purchaseFields)
	dtos, err := pagesUpTo[purchaseDTO](ctx, c, op, "/orders", params, syncMaxPages, syncRetries)
	if err != nil {
		return nil, err
	}
	out := make([]customer.Purchase, 0, len(dtos))
	for _, d := range dtos {
		if d.PaymentStatus != "paid" || d.Status == "cancelled" || d.Customer == nil || d.Customer.ID <= 0 {
			continue
		}
		paid, err := parseOptionalTime(d.PaidAt)
		if err != nil {
			return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("pedido %d: %w", d.ID, err))
		}
		total, err := checkoutAmount(d.Total)
		if err != nil {
			return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("pedido %d: %w", d.ID, err))
		}
		out = append(out, customer.Purchase{CustomerID: d.Customer.ID, OrderID: d.ID, PaidAt: paid, Total: total})
	}
	return out, nil
}

// parseOptionalTime acepta una fecha vacía como cero.
func parseOptionalTime(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}, nil
	}
	return parseCheckoutTime(raw)
}
