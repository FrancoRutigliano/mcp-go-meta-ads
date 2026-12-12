package registry

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Verdict es el veredicto de una medición.
type Verdict string

const (
	VerdictImproved Verdict = "improved"
	VerdictSame     Verdict = "same"
	VerdictWorse    Verdict = "worse"
)

const (
	minWindowDays       = 3
	verdictThresholdPct = 10.0
	// fullConfidenceDays: con dos semanas de datos la medición se considera firme.
	fullConfidenceDays = 14.0
)

// lowerIsBetter son las métricas donde bajar es mejorar (costos y frecuencia).
var lowerIsBetter = map[string]bool{"cpa": true, "cpc": true, "cpm": true, "frequency": true}

// LowerIsBetter indica si la métrica mejora cuando baja.
func LowerIsBetter(metric string) bool {
	return lowerIsBetter[metric] || strings.HasPrefix(metric, "cost_per_")
}

// Outcome es el resultado medido de una recomendación ejecutada.
type Outcome struct {
	ID               int64
	RecommendationID int64
	MeasuredAt       time.Time
	WindowDays       int
	MetricsAfter     Metrics
	DeltaPct         Metrics
	Verdict          Verdict
	Confidence       float64
}

// OutcomeInput son los datos de una medición.
type OutcomeInput struct {
	WindowDays    int
	MetricsAfter  Metrics
	PrimaryMetric string
}

// Measure compara las métricas después del cambio contra la línea base.
func Measure(rec Recommendation, in OutcomeInput, now time.Time) (Outcome, error) {
	if err := validateOutcome(rec, in); err != nil {
		return Outcome{}, err
	}
	return Outcome{
		RecommendationID: rec.ID,
		MeasuredAt:       now,
		WindowDays:       in.WindowDays,
		MetricsAfter:     in.MetricsAfter.Clone(),
		DeltaPct:         deltas(rec.Baseline, in.MetricsAfter),
		Verdict:          verdict(in.PrimaryMetric, rec.Baseline[in.PrimaryMetric], in.MetricsAfter[in.PrimaryMetric]),
		Confidence:       round2(math.Min(1, float64(in.WindowDays)/fullConfidenceDays)),
	}, nil
}

func validateOutcome(rec Recommendation, in OutcomeInput) error {
	invalid := func(msg string) error { return fmt.Errorf("%w: %s", ErrInvalidOutcome, msg) }
	_, hasBefore := rec.Baseline[in.PrimaryMetric]
	_, hasAfter := in.MetricsAfter[in.PrimaryMetric]
	switch {
	case rec.Status != StatusExecuted:
		return invalid(fmt.Sprintf("sólo se mide una recomendación ejecutada (estado %s)", rec.Status))
	case in.WindowDays < minWindowDays:
		return invalid(fmt.Sprintf("la ventana mínima es de %d días", minWindowDays))
	case in.PrimaryMetric == "":
		return invalid("falta la métrica principal")
	case !hasBefore:
		return invalid(fmt.Sprintf("la línea base no tiene %q", in.PrimaryMetric))
	case !hasAfter:
		return invalid(fmt.Sprintf("las métricas nuevas no tienen %q", in.PrimaryMetric))
	}
	return nil
}

// deltas calcula la variación % de cada métrica con línea base distinta de cero.
func deltas(before, after Metrics) Metrics {
	out := Metrics{}
	for k, a := range after {
		b, ok := before[k]
		if !ok || b == 0 {
			continue
		}
		out[k] = round2((a - b) / b * 100)
	}
	return out
}

func verdict(metric string, before, after float64) Verdict {
	sign := 1.0
	if LowerIsBetter(metric) {
		sign = -1
	}
	if before == 0 {
		return verdictFromChange(sign * (after - before))
	}
	// Redondeo antes de comparar: 1,1 vs 1,0 da 10,000000000000009 en float.
	gain := round2(sign * (after - before) / before * 100)
	switch {
	case gain > verdictThresholdPct:
		return VerdictImproved
	case gain < -verdictThresholdPct:
		return VerdictWorse
	}
	return VerdictSame
}

// verdictFromChange decide sin porcentaje, cuando la base es cero.
func verdictFromChange(gain float64) Verdict {
	switch {
	case gain > 0:
		return VerdictImproved
	case gain < 0:
		return VerdictWorse
	}
	return VerdictSame
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
