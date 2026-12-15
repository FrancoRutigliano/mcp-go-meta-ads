// Package recovery es la recuperación de carritos abandonados de Tiendanube
// por mail, con la aprobación de Franco antes de cada envío (DECISIONES.md #46).
package recovery

import (
	"sort"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

const (
	// DefaultDays es el período por defecto de la lectura.
	DefaultDays = 7
	// MaxAgeDays: Tiendanube no devuelve carritos más viejos, y a uno más
	// viejo no se le escribe.
	MaxAgeDays = 30
	// topProducts es cuántos productos más abandonados muestra el resumen.
	topProducts = 5
)

// Item es un producto que quedó en el carrito.
type Item struct {
	ProductID int64
	VariantID int64
	Name      string
	Variant   string // talle, color: "M / Negro"; "" si no tiene
	Quantity  int
	Price     domain.Money // precio unitario
	ImageURL  string       // foto del producto (https), "" si no tiene
}

// Label es el nombre con la variante: "Boina (M / Negro)".
func (it Item) Label() string {
	if it.Variant == "" {
		return it.Name
	}
	return it.Name + " (" + it.Variant + ")"
}

// Checkout es un carrito abandonado.
type Checkout struct {
	ID           int64
	ContactName  string
	ContactEmail string
	Items        []Item
	Subtotal     domain.Money // productos, sin envío
	Shipping     domain.Money // envío que paga el cliente
	Total        domain.Money
	RecoveryURL  string // abandoned_checkout_url: vuelve al carrito
	CreatedAt    time.Time
	CompletedAt  *time.Time // no nil = se convirtió en compra
	// NotifiedByStore: Tiendanube ya le mandó su mail automático.
	NotifiedByStore bool
}

// Completed dice si el carrito terminó en compra.
func (c Checkout) Completed() bool { return c.CompletedAt != nil }

// Recoverable dice si al carrito se le puede escribir: no se completó, tiene
// mail y no es más viejo que MaxAgeDays.
func (c Checkout) Recoverable(now time.Time) bool {
	return !c.Completed() && c.ContactEmail != "" && !c.TooOld(now)
}

// TooOld dice si el carrito pasó los MaxAgeDays.
func (c Checkout) TooOld(now time.Time) bool {
	return now.Sub(c.CreatedAt) > MaxAgeDays*24*time.Hour
}

// ProductCount es un producto y cuántos carritos lo dejaron.
type ProductCount struct {
	ProductID int64
	Name      string
	Carts     int // carritos distintos que lo tienen
	Units     int
}

// Summary resume los carritos abandonados de un período.
type Summary struct {
	Count       int
	Total       domain.Money
	Average     domain.Money
	TopProducts []ProductCount
}

// Summarize arma el resumen. Los productos se ordenan por carritos, después
// por unidades y después por nombre, para que el orden no dependa de la API.
func Summarize(cs []Checkout) Summary {
	s := Summary{Count: len(cs)}
	byID := map[int64]*ProductCount{}
	for _, c := range cs {
		s.Total.Cents += c.Total.Cents
		seen := map[int64]bool{}
		for _, it := range c.Items {
			pc := byID[it.ProductID]
			if pc == nil {
				pc = &ProductCount{ProductID: it.ProductID, Name: it.Name}
				byID[it.ProductID] = pc
			}
			pc.Units += it.Quantity
			if !seen[it.ProductID] {
				seen[it.ProductID] = true
				pc.Carts++
			}
		}
	}
	if s.Count > 0 {
		s.Average = domain.Money{Cents: s.Total.Cents / int64(s.Count)}
	}
	s.TopProducts = rankProducts(byID)
	return s
}

func rankProducts(byID map[int64]*ProductCount) []ProductCount {
	all := make([]ProductCount, 0, len(byID))
	for _, pc := range byID {
		all = append(all, *pc)
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.Carts != b.Carts {
			return a.Carts > b.Carts
		}
		if a.Units != b.Units {
			return a.Units > b.Units
		}
		return a.Name < b.Name
	})
	if len(all) > topProducts {
		all = all[:topProducts]
	}
	return all
}
