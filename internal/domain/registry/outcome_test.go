package registry

import (
	"errors"
	"math"
	"testing"
	"time"
)

func executedRec(baseline Metrics) Recommendation {
	return Recommendation{ID: 7, Status: StatusExecuted, Baseline: baseline}
}

func TestMeasureComputesDeltasAndVerdict(t *testing.T) {
	now := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		before  Metrics
		after   Metrics
		primary string
		want    Verdict
	}{
		{"CTR sube más de 10 %", Metrics{"ctr": 1.0}, Metrics{"ctr": 1.2}, "ctr", VerdictImproved},
		{"CTR baja más de 10 %", Metrics{"ctr": 1.0}, Metrics{"ctr": 0.8}, "ctr", VerdictWorse},
		{"CTR casi igual", Metrics{"ctr": 1.0}, Metrics{"ctr": 1.05}, "ctr", VerdictSame},
		{"CPA baja: mejora", Metrics{"cpa": 10000}, Metrics{"cpa": 8000}, "cpa", VerdictImproved},
		{"CPA sube: empeora", Metrics{"cpa": 10000}, Metrics{"cpa": 12000}, "cpa", VerdictWorse},
		{"justo 10 % no alcanza", Metrics{"ctr": 1.0}, Metrics{"ctr": 1.1}, "ctr", VerdictSame},
		{"compras desde cero: mejora", Metrics{"purchases": 0}, Metrics{"purchases": 2}, "purchases", VerdictImproved},
		{"compras cero y cero: igual", Metrics{"purchases": 0}, Metrics{"purchases": 0}, "purchases", VerdictSame},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, err := Measure(executedRec(tt.before), OutcomeInput{WindowDays: 7, MetricsAfter: tt.after, PrimaryMetric: tt.primary}, now)

			if err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
			if o.Verdict != tt.want {
				t.Errorf("veredicto = %s, quería %s (delta %v)", o.Verdict, tt.want, o.DeltaPct)
			}
		})
	}
}

func TestMeasureDeltaPctPerMetric(t *testing.T) {
	o, err := Measure(executedRec(Metrics{"ctr": 2, "cpa": 1000, "purchases": 0}),
		OutcomeInput{WindowDays: 14, MetricsAfter: Metrics{"ctr": 3, "cpa": 750, "purchases": 1, "extra": 5}, PrimaryMetric: "ctr"},
		time.Now())
	if err != nil {
		t.Fatal(err)
	}

	if o.DeltaPct["ctr"] != 50 || o.DeltaPct["cpa"] != -25 {
		t.Errorf("deltas = %v", o.DeltaPct)
	}
	if _, ok := o.DeltaPct["purchases"]; ok {
		t.Error("no se puede calcular % desde una base cero")
	}
	if _, ok := o.DeltaPct["extra"]; ok {
		t.Error("una métrica sin línea base no tiene delta")
	}
	if o.Confidence != 1 || o.RecommendationID != 7 {
		t.Errorf("confianza %v, id %d", o.Confidence, o.RecommendationID)
	}
}

func TestMeasureConfidenceGrowsWithWindow(t *testing.T) {
	o3, _ := Measure(executedRec(Metrics{"ctr": 1}), OutcomeInput{WindowDays: 3, MetricsAfter: Metrics{"ctr": 1}, PrimaryMetric: "ctr"}, time.Now())
	o7, _ := Measure(executedRec(Metrics{"ctr": 1}), OutcomeInput{WindowDays: 7, MetricsAfter: Metrics{"ctr": 1}, PrimaryMetric: "ctr"}, time.Now())

	if math.Abs(o3.Confidence-0.21) > 0.001 || o7.Confidence != 0.5 {
		t.Errorf("confianzas %v y %v", o3.Confidence, o7.Confidence)
	}
}

func TestMeasureRejectsInvalidInput(t *testing.T) {
	base := Metrics{"ctr": 1}
	tests := []struct {
		name string
		rec  Recommendation
		in   OutcomeInput
	}{
		{"ventana menor a 3 días", executedRec(base), OutcomeInput{WindowDays: 2, MetricsAfter: Metrics{"ctr": 1}, PrimaryMetric: "ctr"}},
		{"sin métrica principal", executedRec(base), OutcomeInput{WindowDays: 3, MetricsAfter: Metrics{"ctr": 1}}},
		{"principal sin línea base", executedRec(base), OutcomeInput{WindowDays: 3, MetricsAfter: Metrics{"cpa": 1}, PrimaryMetric: "cpa"}},
		{"principal sin valor después", executedRec(base), OutcomeInput{WindowDays: 3, MetricsAfter: Metrics{"cpa": 1}, PrimaryMetric: "ctr"}},
		{"recomendación sin ejecutar", Recommendation{Status: StatusApproved, Baseline: base}, OutcomeInput{WindowDays: 3, MetricsAfter: Metrics{"ctr": 1}, PrimaryMetric: "ctr"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Measure(tt.rec, tt.in, time.Now()); !errors.Is(err, ErrInvalidOutcome) {
				t.Fatalf("error = %v, quería ErrInvalidOutcome", err)
			}
		})
	}
}

func TestLowerIsBetter(t *testing.T) {
	for _, m := range []string{"cpa", "cpc", "cpm", "frequency", "cost_per_purchase"} {
		if !LowerIsBetter(m) {
			t.Errorf("%s debería ser mejor cuanto más bajo", m)
		}
	}
	for _, m := range []string{"ctr", "roas", "purchases", "revenue"} {
		if LowerIsBetter(m) {
			t.Errorf("%s debería ser mejor cuanto más alto", m)
		}
	}
}
