// Package mailquota reparte el cupo diario de mails entre los tipos de mail
// (DECISIONES.md #65). Cada tipo tiene un tope y puede tener lugar
// reservado: lo reservado de un tipo que todavía no se usó no lo puede
// gastar ningún otro, así una campaña grande no deja sin lugar a los
// carritos. Además hay un tope total del servidor y los del plan de Resend.
package mailquota

import (
	"errors"
	"fmt"
	"maps"
	"time"
)

// Kind es un tipo de mail.
type Kind string

// Los tipos de mail que salen hoy. Uno nuevo se suma acá y en Kinds.
const (
	KindRecovery Kind = "carrito"
	KindPurchase Kind = "post_compra"
	KindCampaign Kind = "campana"
	KindTest     Kind = "prueba"
)

const (
	// MaxMails acota cualquier número de la configuración: más que eso es un
	// error de tipeo, no un plan de Resend.
	MaxMails = 10_000_000
	// DefaultTestCap es el tope inicial de los mails de prueba: hasta 5
	// direcciones por versión, varias versiones y alguna prueba repetida.
	DefaultTestCap = 20
	// initialSetBy es quién figura en la configuración que arma el servidor
	// la primera vez.
	initialSetBy = "configuración inicial (variables de Railway)"
)

var (
	// ErrInvalidSettings: la configuración no cierra.
	ErrInvalidSettings = errors.New("los cupos de mails no son válidos")
	// ErrNoRoom: el tipo de mail no tiene lugar hoy (su tope, el total, lo
	// que tienen reservado los otros tipos o el plan del mes).
	ErrNoRoom = errors.New("no queda cupo de mails hoy")
)

// Kinds son todos los tipos, en el orden en que se muestran.
func Kinds() []Kind { return []Kind{KindRecovery, KindPurchase, KindCampaign, KindTest} }

// Limit es el cupo diario de un tipo: Reserve es el lugar que nadie más
// puede gastar y Cap lo máximo que puede mandar en un día.
type Limit struct {
	Reserve int `json:"reserve"`
	Cap     int `json:"cap"`
}

// Settings es la configuración de los cupos. Cero en un límite del plan
// quiere decir que el plan no tiene ese tope.
type Settings struct {
	PlanMonthly int // mails por mes del plan de Resend (0 = sin tope)
	PlanDaily   int // mails por día del plan de Resend (0 = sin tope)
	DailyTotal  int // tope diario del servidor, entre todos los tipos
	Limits      map[Kind]Limit
	SetBy       string
	SetAt       time.Time
}

// InitialCaps son los topes de antes (variables de Railway), con los que
// se arma la primera configuración.
type InitialCaps struct {
	Recovery, Purchase, Campaign int
}

// Defaults arma la primera configuración con el comportamiento de antes:
// carritos y post compra tienen reservado todo su tope (una campaña no se
// los puede gastar) y el total es la suma de los topes.
func Defaults(c InitialCaps) Settings {
	limits := map[Kind]Limit{
		KindRecovery: {Reserve: c.Recovery, Cap: c.Recovery},
		KindPurchase: {Reserve: c.Purchase, Cap: c.Purchase},
		KindCampaign: {Cap: c.Campaign},
		KindTest:     {Cap: DefaultTestCap},
	}
	return Settings{DailyTotal: c.Recovery + c.Purchase + c.Campaign + DefaultTestCap, Limits: limits, SetBy: initialSetBy}
}

// WithLimit devuelve una copia con el límite de k cambiado.
func (s Settings) WithLimit(k Kind, l Limit) Settings {
	out := s
	out.Limits = maps.Clone(s.Limits)
	if out.Limits == nil {
		out.Limits = map[Kind]Limit{}
	}
	out.Limits[k] = l
	return out
}

// Validate revisa que la configuración cierre.
func (s Settings) Validate() error {
	checks := []func() error{s.validatePlan, s.validateLimits}
	for _, check := range checks {
		if err := check(); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidSettings, err)
		}
	}
	return nil
}

func (s Settings) validatePlan() error {
	switch {
	case !inRange(s.PlanMonthly, 0) || !inRange(s.PlanDaily, 0) || !inRange(s.DailyTotal, 1):
		return fmt.Errorf("el tope total va de 1 a %d y los del plan de 0 (sin tope) a %d", MaxMails, MaxMails)
	case s.PlanDaily > 0 && s.DailyTotal > s.PlanDaily:
		return fmt.Errorf("el tope total por día (%d) no puede pasar el del plan de Resend (%d)", s.DailyTotal, s.PlanDaily)
	case s.PlanMonthly > 0 && s.DailyTotal > s.PlanMonthly:
		return fmt.Errorf("el tope total por día (%d) no puede pasar el del plan por mes (%d)", s.DailyTotal, s.PlanMonthly)
	}
	return nil
}

func (s Settings) validateLimits() error {
	if len(s.Limits) != len(Kinds()) {
		return fmt.Errorf("tiene que haber un cupo para cada tipo: %v", Kinds())
	}
	reserved := 0
	for _, k := range Kinds() {
		l, ok := s.Limits[k]
		switch {
		case !ok:
			return fmt.Errorf("falta el cupo de %s", k)
		case l.Reserve < 0 || l.Reserve > l.Cap:
			return fmt.Errorf("%s: lo reservado (%d) va de 0 al tope del tipo (%d)", k, l.Reserve, l.Cap)
		case l.Cap > s.DailyTotal:
			return fmt.Errorf("%s: el tope (%d) no puede pasar el total por día (%d)", k, l.Cap, s.DailyTotal)
		}
		reserved += l.Reserve
	}
	if reserved > s.DailyTotal {
		return fmt.Errorf("lo reservado entre todos (%d) no entra en el total por día (%d)", reserved, s.DailyTotal)
	}
	return nil
}

func inRange(n, lowest int) bool { return n >= lowest && n <= MaxMails }

// DayLimit es el tope diario que vale: el del servidor o el del plan, el menor.
func (s Settings) DayLimit() int {
	if s.PlanDaily > 0 {
		return min(s.DailyTotal, s.PlanDaily)
	}
	return s.DailyTotal
}

// Usage son los mails que salieron o pudieron salir: por tipo en el día y,
// entre todos, en el mes.
type Usage struct {
	Day   map[Kind]int
	Month int
}

// DayTotal son los del día entre todos los tipos.
func (u Usage) DayTotal() int {
	total := 0
	for _, n := range u.Day {
		total += n
	}
	return total
}

// Free es cuántos mails más de tipo k pueden salir hoy: su tope, el total
// menos lo que los otros tipos tienen reservado y no usaron, y el mes.
func (s Settings) Free(u Usage, k Kind) int {
	l, ok := s.Limits[k]
	if !ok {
		return 0
	}
	free := min(l.Cap-u.Day[k], s.DayLimit()-u.DayTotal()-s.reservedForOthers(u, k))
	if s.PlanMonthly > 0 {
		free = min(free, s.PlanMonthly-u.Month)
	}
	return max(free, 0)
}

func (s Settings) reservedForOthers(u Usage, k Kind) int {
	held := 0
	for other, l := range s.Limits {
		if other != k {
			held += max(l.Reserve-u.Day[other], 0)
		}
	}
	return held
}

// Allows dice si n mails de tipo k entran hoy.
func (s Settings) Allows(u Usage, k Kind, n int) bool {
	return n > 0 && s.Free(u, k) >= n
}

// Window es desde cuándo se cuenta: el día y el mes en la zona de la cuenta.
type Window struct {
	Day   time.Time
	Month time.Time
}

// WindowAt es la ventana del momento now, en loc.
func WindowAt(now time.Time, loc *time.Location) Window {
	t := now.In(loc)
	return Window{
		Day:   time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc),
		Month: time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc),
	}
}

// Gate es el pedido de lugar para mandar Mails mails de tipo Kind, que la
// base revisa en la misma transacción que toma el mail.
type Gate struct {
	Kind   Kind
	Mails  int
	Window Window
}

// KindReport es el cupo de un tipo.
type KindReport struct {
	Kind    Kind `json:"kind"`
	Used    int  `json:"used_today"`
	Reserve int  `json:"reserved"`
	Cap     int  `json:"cap"`
	Free    int  `json:"free_now"`
}

// Report es el cupo usado y libre de hoy y del mes.
type Report struct {
	Kinds      []KindReport `json:"kinds"`
	DayUsed    int          `json:"day_used"`
	DayLimit   int          `json:"day_limit"`
	MonthUsed  int          `json:"month_used"`
	MonthLimit int          `json:"month_limit"` // 0 = el plan no tiene tope por mes
	MonthFree  int          `json:"month_free"`  // -1 = sin tope
}

// Report arma el resumen de los cupos.
func (s Settings) Report(u Usage) Report {
	r := Report{DayUsed: u.DayTotal(), DayLimit: s.DayLimit(), MonthUsed: u.Month, MonthLimit: s.PlanMonthly, MonthFree: -1}
	if s.PlanMonthly > 0 {
		r.MonthFree = max(s.PlanMonthly-u.Month, 0)
	}
	for _, k := range Kinds() {
		l := s.Limits[k]
		r.Kinds = append(r.Kinds, KindReport{Kind: k, Used: u.Day[k], Reserve: l.Reserve, Cap: l.Cap, Free: s.Free(u, k)})
	}
	return r
}
