// Package customer es la copia de los clientes de Tiendanube en Postgres
// (DECISIONES.md #61): lo justo para armar grupos y mandarles mails. Nombre,
// mail, si acepta publicidad y sus compras pagadas. Ni dirección, ni teléfono,
// ni documento.
package customer

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

const (
	// MaxDays acota los filtros por días desde la última compra.
	MaxDays = 3650
	// MaxExamples y DefaultExamples son los ejemplos que ve Duet por grupo.
	MaxExamples     = 20
	DefaultExamples = 5
	// SyncHour es la hora argentina desde la que corre la copia del día.
	SyncHour = 4
	// minKeptRatio: una copia nueva con menos de la mitad de los clientes de
	// la anterior se toma como un error de Tiendanube y no se guarda.
	minKeptRatio = 0.5
)

// argentina es la hora de la tienda (sin horario de verano).
var argentina = time.FixedZone("ART", -3*60*60)

var (
	// ErrSuspiciousShrink: Tiendanube devolvió muchos menos clientes que la
	// copia anterior. Se deja la anterior antes que borrar clientes de más.
	ErrSuspiciousShrink = errors.New("customer: la copia nueva tiene menos de la mitad que la anterior")
	// ErrInvalidFilter es un filtro de grupo que no tiene sentido.
	ErrInvalidFilter = errors.New("customer: filtro inválido")
)

// Customer es lo que se trae de Tiendanube por cliente.
type Customer struct {
	ID               int64
	Name             string
	Email            string
	AcceptsMarketing bool
	CreatedAt        time.Time
}

// Purchase es un pedido pagado y no cancelado de un cliente.
type Purchase struct {
	CustomerID int64
	OrderID    int64
	PaidAt     time.Time
	Total      domain.Money
}

// Record es la fila guardada: el cliente con el resumen de sus compras.
type Record struct {
	Customer
	PaidOrders  int
	Spent       domain.Money
	FirstPaidAt *time.Time
	LastPaidAt  *time.Time
}

// Summarize junta clientes y compras. Saltea a los que pidieron que se borren
// sus datos (redacted) y los repetidos entre páginas. Las compras de invitados
// (sin cliente en la lista) no cuentan para nadie.
func Summarize(customers []Customer, purchases []Purchase, redacted map[int64]bool) []Record {
	byCustomer := make(map[int64][]Purchase, len(customers))
	seenOrder := make(map[int64]bool, len(purchases))
	for _, p := range purchases {
		if seenOrder[p.OrderID] {
			continue
		}
		seenOrder[p.OrderID] = true
		byCustomer[p.CustomerID] = append(byCustomer[p.CustomerID], p)
	}

	out := make([]Record, 0, len(customers))
	seen := make(map[int64]bool, len(customers))
	for _, c := range customers {
		if c.ID <= 0 || seen[c.ID] || redacted[c.ID] {
			continue
		}
		seen[c.ID] = true
		out = append(out, summarize(c, byCustomer[c.ID]))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func summarize(c Customer, purchases []Purchase) Record {
	r := Record{Customer: Customer{
		ID: c.ID, Name: clean(c.Name), Email: strings.ToLower(clean(c.Email)),
		AcceptsMarketing: c.AcceptsMarketing, CreatedAt: c.CreatedAt,
	}}
	for _, p := range purchases {
		r.PaidOrders++
		r.Spent = domain.Money{Cents: r.Spent.Cents + max(p.Total.Cents, 0)}
		paid := p.PaidAt
		if paid.IsZero() {
			// Pagado sin fecha: cuenta la compra, pero no inventa una fecha.
			continue
		}
		if r.FirstPaidAt == nil || paid.Before(*r.FirstPaidAt) {
			r.FirstPaidAt = &paid
		}
		if r.LastPaidAt == nil || paid.After(*r.LastPaidAt) {
			r.LastPaidAt = &paid
		}
	}
	return r
}

// clean saca espacios de los bordes y los caracteres nulos, que Postgres
// rechaza en un texto (una fila así haría fallar la copia entera todos los días).
func clean(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\x00", ""))
}

// CheckShrink frena una copia que perdería más de la mitad de los clientes
// (o de las compras: sirve igual para las dos cuentas).
func CheckShrink(previous, now int) error {
	if previous == 0 {
		return nil
	}
	if float64(now) < float64(previous)*minKeptRatio {
		return fmt.Errorf("%w (%d antes, %d ahora)", ErrSuspiciousShrink, previous, now)
	}
	return nil
}

// Due dice si toca la copia del día: nunca corrió bien, o la última buena es
// anterior a las SyncHour de hoy (o de ayer, si todavía no son las SyncHour).
func Due(lastOK, now time.Time) bool {
	if lastOK.IsZero() {
		return true
	}
	local := now.In(argentina)
	start := time.Date(local.Year(), local.Month(), local.Day(), SyncHour, 0, 0, 0, argentina)
	if local.Before(start) {
		start = start.AddDate(0, 0, -1)
	}
	return lastOK.Before(start)
}

// Filter es un grupo de clientes. Los punteros nil no filtran.
type Filter struct {
	MinOrders        *int
	MaxOrders        *int
	BoughtWithinDays *int // última compra en los últimos N días
	NotBoughtInDays  *int // compró alguna vez, pero no en los últimos N días
	OnlyMarketing    bool // sólo los que aceptan publicidad
	Limit            int  // ejemplos; 0 = DefaultExamples
}

// Validate rechaza filtros sin sentido.
func (f Filter) Validate() error {
	if err := nonNegative("min_orders", f.MinOrders); err != nil {
		return err
	}
	if err := nonNegative("max_orders", f.MaxOrders); err != nil {
		return err
	}
	if f.MinOrders != nil && f.MaxOrders != nil && *f.MinOrders > *f.MaxOrders {
		return fmt.Errorf("%w: min_orders es mayor que max_orders", ErrInvalidFilter)
	}
	if err := days("bought_within_days", f.BoughtWithinDays); err != nil {
		return err
	}
	if err := days("not_bought_in_days", f.NotBoughtInDays); err != nil {
		return err
	}
	if f.BoughtWithinDays != nil && f.NotBoughtInDays != nil && *f.NotBoughtInDays >= *f.BoughtWithinDays {
		return fmt.Errorf("%w: not_bought_in_days tiene que ser menor que bought_within_days", ErrInvalidFilter)
	}
	neverBought := f.MaxOrders != nil && *f.MaxOrders == 0
	if neverBought && (f.BoughtWithinDays != nil || f.NotBoughtInDays != nil) {
		return fmt.Errorf("%w: los que nunca compraron no tienen fecha de compra", ErrInvalidFilter)
	}
	if f.Limit < 0 || f.Limit > MaxExamples {
		return fmt.Errorf("%w: limit va de 0 a %d", ErrInvalidFilter, MaxExamples)
	}
	return nil
}

// Examples es la cantidad de ejemplos a mostrar.
func (f Filter) Examples() int {
	if f.Limit == 0 {
		return DefaultExamples
	}
	return f.Limit
}

func nonNegative(name string, n *int) error {
	if n != nil && *n < 0 {
		return fmt.Errorf("%w: %s no puede ser negativo", ErrInvalidFilter, name)
	}
	return nil
}

func days(name string, n *int) error {
	if n != nil && (*n < 1 || *n > MaxDays) {
		return fmt.Errorf("%w: %s va de 1 a %d", ErrInvalidFilter, name, MaxDays)
	}
	return nil
}

// FirstName es el primer nombre con mayúscula inicial: lo único del nombre que
// ve Duet en los ejemplos.
func FirstName(name string) string {
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return ""
	}
	first := strings.ToLower(fields[0])
	r, size := utf8.DecodeRuneInString(first)
	return string(unicode.ToUpper(r)) + first[size:]
}

// Sync es una corrida de la copia.
type Sync struct {
	ID         int64
	StartedAt  time.Time
	FinishedAt time.Time
	OK         bool
	Customers  int
	PaidOrders int
	Detail     string
}

// Bucket es un tramo de clientes por última compra.
type Bucket struct {
	Label         string
	Customers     int
	WithMarketing int
}

// Overview es el panorama de toda la copia.
type Overview struct {
	Customers     int
	WithMarketing int
	Buyers        int
	RepeatBuyers  int
	NeverBought   int
	ByRecency     []Bucket
}

// RecencyBuckets son los tramos de días desde la última compra.
var RecencyBuckets = []struct {
	Label    string
	From, To int // días: From <= días < To; To 0 = sin tope
}{
	{"compraron en los últimos 30 días", 0, 30},
	{"compraron hace 30 a 90 días", 30, 90},
	{"compraron hace 90 a 180 días", 90, 180},
	{"compraron hace 180 a 365 días", 180, 365},
	{"compraron hace más de un año", 365, 0},
}

// Example es un cliente de muestra, sin el mail.
type Example struct {
	CustomerID int64
	FirstName  string
	PaidOrders int
	Spent      domain.Money
	LastPaidAt *time.Time
}

// Segment es el resultado de un filtro.
type Segment struct {
	Customers     int
	WithMarketing int
	Spent         domain.Money
	Examples      []Example
}

// Redaction es el pedido de Tiendanube de borrar los datos de un cliente.
type Redaction struct {
	CustomerID int64
	Email      string
	OrderIDs   []int64
}

// Validate exige el cliente: sin id no se sabe a quién borrar.
func (r Redaction) Validate() error {
	if r.CustomerID <= 0 {
		return errors.New("customer: el pedido de borrado no trae el id del cliente")
	}
	return nil
}
