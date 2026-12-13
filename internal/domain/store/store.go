// Package store modela los datos de la tienda (Tiendanube) que el servidor lee:
// productos con su stock y pedidos con sus ventas reales. Es sólo lectura: nada
// de acá cambia la tienda.
package store

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// Product es un producto de la tienda.
type Product struct {
	ID         int64
	Name       string
	Categories []string
	Published  bool
	URL        string
	ImageURL   string
	Variants   []Variant
}

// Variant es una variante (talle, color) con su precio y stock.
type Variant struct {
	ID               int64
	SKU              string
	Values           []string
	Price            domain.Money
	PromotionalPrice *domain.Money
	// Stock nil significa que la tienda no controla el stock: siempre disponible.
	Stock *int
	// Cost es el costo cargado en Tiendanube; nil si no está cargado.
	Cost *domain.Money
}

// Sellable indica si el producto está publicado y tiene stock: lo único que
// tiene sentido promocionar.
func (p Product) Sellable() bool { return p.Published && p.InStock() }

// InStock indica si alguna variante tiene stock.
func (p Product) InStock() bool {
	for _, v := range p.Variants {
		if v.Stock == nil || *v.Stock > 0 {
			return true
		}
	}
	return false
}

// Order es un pedido de la tienda, sin datos personales del cliente.
type Order struct {
	ID            int64
	Number        int64
	CreatedAt     time.Time
	Status        string // open, closed, cancelled
	PaymentStatus string // paid, pending, refunded, voided, ...
	Total         domain.Money
	Subtotal      domain.Money
	Discount      domain.Money
	ShippingCost  domain.Money
	Gateway       string
	PaymentMethod string
	LandingPage   string // sin parámetros de la URL
	UTM           map[string]string
	Origin        string
	Items         []OrderItem
}

// OrderItem es una línea de un pedido.
type OrderItem struct {
	ProductID int64
	VariantID int64
	Name      string
	Quantity  int
	Price     domain.Money
}

// IsSale indica si el pedido cuenta como venta real: pagado y no cancelado.
func (o Order) IsSale() bool {
	return o.PaymentStatus == "paid" && o.Status != "cancelled"
}

// Orígenes conocidos de una venta.
const (
	OriginMeta    = "meta"
	OriginUnknown = "directo_o_desconocido"
)

var metaSources = map[string]bool{"facebook": true, "instagram": true, "fb": true, "ig": true, "meta": true}

// isMetaSource compara cada palabra del utm_source (separada por _ - . / : o
// espacio) contra las fuentes de Meta; "signup" o "digital" no cuentan.
func isMetaSource(src string) bool {
	words := strings.FieldsFunc(src, func(r rune) bool { return strings.ContainsRune("_-./: ", r) })
	for _, w := range words {
		if metaSources[w] {
			return true
		}
	}
	return false
}

// Origin deduce de dónde vino la venta a partir de la página de entrada y los UTM.
// fbclid marca un clic en un anuncio o publicación de Facebook o Instagram.
func Origin(landing string, utm map[string]string) string {
	if src := strings.ToLower(strings.TrimSpace(utm["utm_source"])); src != "" {
		if isMetaSource(src) {
			return OriginMeta
		}
		return src
	}
	u, err := url.Parse(landing)
	if err != nil || landing == "" {
		return OriginUnknown
	}
	q := u.Query()
	switch {
	case q.Has("fbclid"):
		return OriginMeta
	case q.Has("gclid"):
		return "google"
	}
	return OriginUnknown
}

// StripQuery saca los parámetros de una URL (ids de clic, tokens).
func StripQuery(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.RawQuery, u.Fragment = "", ""
	return u.String()
}

var amountRe = regexp.MustCompile(`^([0-9]{1,12})(?:\.([0-9]+))?$`)

// ErrInvalidAmount: un monto de la tienda no tiene el formato esperado.
var ErrInvalidAmount = errors.New("monto inválido")

// ParseAmount convierte un monto decimal de la API ("58900.00") a centavos.
// Más de 2 decimales se truncan; negativos y textos se rechazan.
func ParseAmount(raw string) (domain.Money, error) {
	m := amountRe.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return domain.Money{}, fmt.Errorf("%w: %q", ErrInvalidAmount, raw)
	}
	pesos, _ := strconv.ParseInt(m[1], 10, 64) // el regex garantiza dígitos
	var cents int64
	if frac := m[2]; frac != "" {
		frac = (frac + "0")[:2]
		cents, _ = strconv.ParseInt(frac, 10, 64)
	}
	return domain.Money{Cents: pesos*100 + cents}, nil
}

// ProductSales son las ventas de un producto en un período.
type ProductSales struct {
	ProductID int64
	Name      string
	Units     int
	Revenue   domain.Money
}

// Summary resume las ventas reales de un período.
type Summary struct {
	Revenue        domain.Money
	Orders         int
	AvgTicket      domain.Money
	ExcludedOrders int // pedidos no pagados o cancelados
	MetaOrders     int // ventas con origen Meta según la página de entrada
	MetaRevenue    domain.Money
	TopByUnits     []ProductSales
	TopByRevenue   []ProductSales
}

// Summarize calcula facturación, pedidos, ticket promedio y los productos más
// vendidos. Sólo cuenta ventas reales (ver IsSale).
func Summarize(orders []Order, top int) Summary {
	var s Summary
	byProduct := map[int64]*ProductSales{}
	for _, o := range orders {
		if !o.IsSale() {
			s.ExcludedOrders++
			continue
		}
		s.Orders++
		s.Revenue.Cents += o.Total.Cents
		if o.Origin == OriginMeta {
			s.MetaOrders++
			s.MetaRevenue.Cents += o.Total.Cents
		}
		for _, it := range o.Items {
			ps, ok := byProduct[it.ProductID]
			if !ok {
				ps = &ProductSales{ProductID: it.ProductID, Name: it.Name}
				byProduct[it.ProductID] = ps
			}
			ps.Units += it.Quantity
			ps.Revenue.Cents += it.Price.Cents * int64(it.Quantity)
		}
	}
	if s.Orders > 0 {
		s.AvgTicket.Cents = s.Revenue.Cents / int64(s.Orders)
	}
	all := make([]ProductSales, 0, len(byProduct))
	for _, ps := range byProduct {
		all = append(all, *ps)
	}
	s.TopByUnits = topBy(all, top, func(a, b ProductSales) bool { return a.Units > b.Units })
	s.TopByRevenue = topBy(all, top, func(a, b ProductSales) bool { return a.Revenue.Cents > b.Revenue.Cents })
	return s
}

func topBy(all []ProductSales, n int, greater func(a, b ProductSales) bool) []ProductSales {
	out := append([]ProductSales(nil), all...)
	sort.Slice(out, func(i, j int) bool {
		if greater(out[i], out[j]) {
			return true
		}
		if greater(out[j], out[i]) {
			return false
		}
		return out[i].ProductID < out[j].ProductID
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}
