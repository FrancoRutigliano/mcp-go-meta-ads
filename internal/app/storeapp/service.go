// Package storeapp son los casos de uso de lectura de la tienda (sección 5.3):
// catálogo con stock, pedidos, resumen de ventas y costos. También verifica el
// stock para los frenos de confirm_action.
package storeapp

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
)

const (
	// productsTTL: el catálogo se cachea para no exceder el límite de la API (paso 4).
	productsTTL = 15 * time.Minute
	// maxRangeDays acota una consulta de pedidos.
	maxRangeDays = 366
	topProducts  = 10
	dateLayout   = "2006-01-02"
)

// Reader es lo que el caso de uso necesita de la tienda.
type Reader interface {
	ListProducts(ctx context.Context) ([]store.Product, error)
	GetProduct(ctx context.Context, id int64) (store.Product, error)
	ListOrders(ctx context.Context, since, until time.Time, status string) ([]store.Order, error)
}

// Service lee la tienda con caché de catálogo.
type Service struct {
	r   Reader
	loc *time.Location
	now func() time.Time

	mu        sync.Mutex
	products  []store.Product
	fetchedAt time.Time
}

// New arma el servicio. loc define qué es "un día" en los rangos de fechas.
func New(r Reader, loc *time.Location, now func() time.Time) *Service {
	return &Service{r: r, loc: loc, now: now}
}

func invalid(op, format string, a ...any) error {
	return domain.NewError(domain.KindInvalidInput, op, fmt.Errorf(format, a...))
}

// catalog devuelve el catálogo, de la caché si tiene menos de 15 minutos.
// Los errores no se cachean.
func (s *Service) catalog(ctx context.Context) ([]store.Product, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.products != nil && s.now().Sub(s.fetchedAt) < productsTTL {
		return s.products, nil
	}
	ps, err := s.r.ListProducts(ctx)
	if err != nil {
		return nil, err
	}
	if ps == nil {
		ps = []store.Product{}
	}
	s.products, s.fetchedAt = ps, s.now()
	return ps, nil
}

// Products devuelve el catálogo, filtrado por categoría (sin distinguir
// mayúsculas) y, si se pide, sólo lo que tiene stock.
func (s *Service) Products(ctx context.Context, category string, inStockOnly bool) ([]store.Product, error) {
	all, err := s.catalog(ctx)
	if err != nil {
		return nil, err
	}
	category = strings.TrimSpace(category)
	out := make([]store.Product, 0, len(all))
	for _, p := range all {
		if inStockOnly && !p.InStock() {
			continue
		}
		if category != "" && !hasCategory(p, category) {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

func hasCategory(p store.Product, category string) bool {
	for _, c := range p.Categories {
		if strings.EqualFold(c, category) {
			return true
		}
	}
	return false
}

// Product devuelve un producto, leído en el momento.
func (s *Service) Product(ctx context.Context, id int64) (store.Product, error) {
	if id <= 0 {
		return store.Product{}, invalid("storeapp.Product", "product_id tiene que ser un entero positivo")
	}
	return s.r.GetProduct(ctx, id)
}

// InStock implementa ports.StockChecker para los frenos. Lee el producto en el
// momento (sin caché) y falla cerrado: cualquier error de Tiendanube impide el
// cambio. Un producto que no existe o no está publicado cuenta como sin stock.
func (s *Service) InStock(ctx context.Context, productID string) (bool, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(productID), 10, 64)
	if err != nil || id <= 0 {
		return false, invalid("storeapp.InStock", "product_id %q no es un id de Tiendanube", productID)
	}
	p, err := s.r.GetProduct(ctx, id)
	if domain.KindOf(err) == domain.KindNotFound {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("no se pudo verificar el stock en Tiendanube: %w", err)
	}
	return p.Sellable(), nil
}

// ParseRange convierte fechas YYYY-MM-DD (incluidas las dos) al rango en la
// zona horaria de la tienda.
func (s *Service) ParseRange(since, until string) (time.Time, time.Time, error) {
	const op = "storeapp.ParseRange"
	from, err := time.ParseInLocation(dateLayout, strings.TrimSpace(since), s.loc)
	if err != nil {
		return time.Time{}, time.Time{}, invalid(op, "since tiene que ser una fecha AAAA-MM-DD")
	}
	to, err := time.ParseInLocation(dateLayout, strings.TrimSpace(until), s.loc)
	if err != nil {
		return time.Time{}, time.Time{}, invalid(op, "until tiene que ser una fecha AAAA-MM-DD")
	}
	if to.Before(from) {
		return time.Time{}, time.Time{}, invalid(op, "until no puede ser anterior a since")
	}
	if to.Sub(from) > maxRangeDays*24*time.Hour {
		return time.Time{}, time.Time{}, invalid(op, "el período no puede superar %d días", maxRangeDays)
	}
	return from, to.AddDate(0, 0, 1).Add(-time.Second), nil
}

var orderStatuses = map[string]bool{"any": true, "open": true, "closed": true, "cancelled": true}

// Orders devuelve los pedidos del período. status vacío = todos.
func (s *Service) Orders(ctx context.Context, since, until, status string) ([]store.Order, error) {
	if status == "" {
		status = "any"
	}
	if !orderStatuses[status] {
		return nil, invalid("storeapp.Orders", "status tiene que ser any, open, closed o cancelled")
	}
	from, to, err := s.ParseRange(since, until)
	if err != nil {
		return nil, err
	}
	return s.r.ListOrders(ctx, from, to, status)
}

// SalesSummary resume las ventas reales del período (pagadas y no canceladas).
func (s *Service) SalesSummary(ctx context.Context, since, until string) (store.Summary, error) {
	orders, err := s.Orders(ctx, since, until, "any")
	if err != nil {
		return store.Summary{}, err
	}
	return store.Summarize(orders, topProducts), nil
}

// VariantCost es el costo de una variante, si está cargado en Tiendanube.
type VariantCost struct {
	ProductID int64
	Product   string
	VariantID int64
	Values    []string
	Price     domain.Money
	Cost      *domain.Money
}

// ProductCosts devuelve el costo cargado en Tiendanube de cada variante.
func (s *Service) ProductCosts(ctx context.Context) ([]VariantCost, error) {
	all, err := s.catalog(ctx)
	if err != nil {
		return nil, err
	}
	var out []VariantCost
	for _, p := range all {
		for _, v := range p.Variants {
			out = append(out, VariantCost{ProductID: p.ID, Product: p.Name, VariantID: v.ID,
				Values: v.Values, Price: v.Price, Cost: v.Cost})
		}
	}
	return out, nil
}
