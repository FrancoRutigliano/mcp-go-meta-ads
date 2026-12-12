package app

import (
	"context"
	"sort"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

const (
	// fluctuationThreshold: un desvío diario de hasta 20–30% es normal; más de
	// 50% sostenido merece atención.
	fluctuationThreshold = 0.5
	// minSustainedDays es cuántos días seguidos fuera de rango hacen falta para
	// hablar de un cambio sostenido y no de un pico.
	minSustainedDays = 3
	// minDailyLinkClicks: con menos clics en el día, el costo por clic es ruido.
	minDailyLinkClicks = 5
	// minBaselineDays: días evaluables mínimos para fijar una referencia.
	minBaselineDays = 5
)

// Direction es el sentido de un desvío sostenido del costo.
type Direction string

const (
	DirectionUp   Direction = "up"   // el costo subió (peor)
	DirectionDown Direction = "down" // el costo bajó (mejor)
)

// Fluctuation es una racha de días seguidos con el costo por clic en enlace
// más de un 50% lejos de la referencia, en el mismo sentido.
type Fluctuation struct {
	From, To        time.Time
	Days            int
	Direction       Direction
	AvgDeviationPct float64 // desvío promedio de la racha vs la referencia (%)
}

// EntityTrend es la serie diaria de una entidad con su análisis.
type EntityTrend struct {
	EntityID   string
	EntityName string
	Days       []domain.DailyPoint // ordenados por fecha; Meta omite los días sin entrega
	TotalSpend float64
	// Baseline es la mediana del costo por clic en enlace de los días
	// evaluables. HasBaseline en false: muy pocos días para fijarla.
	Baseline     float64
	HasBaseline  bool
	Fluctuations []Fluctuation
}

// DailyTrend es el resultado del caso de uso.
type DailyTrend struct {
	Level    domain.InsightLevel
	Range    domain.DateRange
	Entities []EntityTrend
	// Truncated: Meta devolvió más filas de las que se leen; la serie está
	// incompleta y los totales y referencias también.
	Truncated bool
}

// GetDailyTrend arma la serie diaria y detecta fluctuaciones sostenidas.
type GetDailyTrend struct {
	reader ports.MetaReader
	now    func() time.Time
}

// NewGetDailyTrend construye el caso de uso con reloj real.
func NewGetDailyTrend(reader ports.MetaReader) *GetDailyTrend {
	return NewGetDailyTrendWithClock(reader, time.Now)
}

// NewGetDailyTrendWithClock permite inyectar un reloj (tests).
func NewGetDailyTrendWithClock(reader ports.MetaReader, now func() time.Time) *GetDailyTrend {
	return &GetDailyTrend{reader: reader, now: now}
}

// Execute devuelve la serie diaria del nivel pedido. entityID vacío trae todas
// las entidades del nivel en la cuenta.
func (uc *GetDailyTrend) Execute(ctx context.Context, level domain.InsightLevel, entityID string, rng *domain.DateRange) (DailyTrend, error) {
	q := domain.DailyQuery{Level: level, EntityID: entityID, Range: resolveRangeWith(uc.now, rng)}
	if err := q.Validate(); err != nil {
		return DailyTrend{}, err
	}

	series, err := uc.reader.GetDailyInsights(ctx, q)
	if err != nil {
		return DailyTrend{}, err
	}

	groups := groupByEntity(series.Points)
	entities := make([]EntityTrend, 0, len(groups))
	for _, g := range groups {
		entities = append(entities, analyzeEntity(g))
	}
	return DailyTrend{Level: level, Range: q.Range, Entities: entities, Truncated: series.Truncated}, nil
}

// groupByEntity agrupa por entidad en orden de id, cada grupo ordenado por fecha.
func groupByEntity(points []domain.DailyPoint) [][]domain.DailyPoint {
	byID := map[string][]domain.DailyPoint{}
	var ids []string
	for _, p := range points {
		if _, seen := byID[p.EntityID]; !seen {
			ids = append(ids, p.EntityID)
		}
		byID[p.EntityID] = append(byID[p.EntityID], p)
	}
	sort.Strings(ids)

	out := make([][]domain.DailyPoint, 0, len(ids))
	for _, id := range ids {
		g := byID[id]
		sort.SliceStable(g, func(i, j int) bool { return g[i].Date.Before(g[j].Date) })
		out = append(out, g)
	}
	return out
}

func analyzeEntity(days []domain.DailyPoint) EntityTrend {
	t := EntityTrend{EntityID: days[0].EntityID, EntityName: days[0].EntityName, Days: days}
	for _, d := range days {
		t.TotalSpend += d.Metrics.Spend
	}
	t.Baseline, t.HasBaseline, t.Fluctuations = detectFluctuations(days)
	return t
}

// costPerLinkClick devuelve el costo por clic en enlace del día, si hay clics
// suficientes para que no sea ruido.
func costPerLinkClick(m domain.Metrics) (float64, bool) {
	if m.LinkClicks < minDailyLinkClicks {
		return 0, false
	}
	return m.Spend / float64(m.LinkClicks), true
}

// detectFluctuations fija la referencia (mediana del costo por clic en enlace
// de los días evaluables) y busca rachas de al menos minSustainedDays días
// seguidos desviados más de fluctuationThreshold en el mismo sentido. Un día no
// evaluable o un hueco en el calendario (Meta omite los días sin entrega) corta
// la racha: no se puede afirmar que el desvío siguió.
//
// Limitación conocida: la mediana incluye a los propios días desviados. Si el
// cambio ocupa la mitad del período o más, la referencia se corre hacia él y no
// se detecta; para eso sirve comparar contra un período anterior.
func detectFluctuations(days []domain.DailyPoint) (baseline float64, ok bool, out []Fluctuation) {
	var costs []float64
	for _, d := range days {
		if c, valid := costPerLinkClick(d.Metrics); valid {
			costs = append(costs, c)
		}
	}
	if len(costs) < minBaselineDays {
		return 0, false, nil
	}
	baseline = median(costs)
	if baseline <= 0 {
		return 0, false, nil
	}

	var run []float64
	var runStart, runEnd time.Time
	var runDir Direction
	flush := func() {
		if len(run) >= minSustainedDays {
			out = append(out, Fluctuation{
				From: runStart, To: runEnd, Days: len(run), Direction: runDir,
				AvgDeviationPct: mean(run) * 100,
			})
		}
		run = nil
	}

	for _, d := range days {
		c, valid := costPerLinkClick(d.Metrics)
		dev := (c - baseline) / baseline
		dir := deviationDirection(dev)
		if !valid || dir == "" {
			flush()
			continue
		}
		if len(run) > 0 && (dir != runDir || !d.Date.Equal(runEnd.AddDate(0, 0, 1))) {
			flush()
		}
		if len(run) == 0 {
			runStart, runDir = d.Date, dir
		}
		run = append(run, dev)
		runEnd = d.Date
	}
	flush()
	return baseline, true, out
}

func deviationDirection(dev float64) Direction {
	switch {
	case dev > fluctuationThreshold:
		return DirectionUp
	case dev < -fluctuationThreshold:
		return DirectionDown
	default:
		return ""
	}
}

func median(xs []float64) float64 {
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

func mean(xs []float64) float64 {
	var sum float64
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}
