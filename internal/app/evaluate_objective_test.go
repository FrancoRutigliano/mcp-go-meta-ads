package app

import (
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// Una campaña de tráfico sin compras no es "datos insuficientes": no busca
// ventas. ROAS y CPA no aplican y la suficiencia se mide por clics en enlace.
func TestEvaluateFor_TrafficWithoutPurchases(t *testing.T) {
	m := domain.Metrics{Spend: 50000, Impressions: 40000, LinkClicks: 600, LinkCTR: 1.5, Frequency: 1.8}

	e := EvaluateFor(m, 30, domain.ObjectiveTraffic, baseThresholds(), baseSufficiency())

	if e.ROAS != domain.StatusNotApplicable || e.CPA != domain.StatusNotApplicable {
		t.Errorf("ROAS/CPA = %q/%q, want no_aplica", e.ROAS, e.CPA)
	}
	if e.Insufficient {
		t.Error("con 600 clics en enlace hay muestra suficiente para una campaña de tráfico")
	}
	if e.Objective != domain.ObjectiveTraffic {
		t.Errorf("Objective = %q", e.Objective)
	}
	if e.CostPerLinkClick == nil || *e.CostPerLinkClick != 50000.0/600 {
		t.Errorf("CostPerLinkClick = %v, want %v", e.CostPerLinkClick, 50000.0/600)
	}
}

func TestEvaluateFor_TrafficFewClicksIsInsufficient(t *testing.T) {
	m := domain.Metrics{Spend: 500, Impressions: 2000, LinkClicks: 10, LinkCTR: 0.5}

	e := EvaluateFor(m, 30, domain.ObjectiveTraffic, baseThresholds(), baseSufficiency())

	if !e.Insufficient {
		t.Error("10 clics en enlace no alcanzan para concluir")
	}
}

func TestEvaluateFor_AwarenessUsesImpressionsAndCPM(t *testing.T) {
	m := domain.Metrics{Spend: 20000, Impressions: 100000, Frequency: 4.2}

	e := EvaluateFor(m, 30, domain.ObjectiveAwareness, baseThresholds(), baseSufficiency())

	if e.Insufficient {
		t.Error("100.000 impresiones alcanzan para una campaña de reconocimiento")
	}
	if e.CPM == nil || *e.CPM != 200 {
		t.Errorf("CPM = %v, want 200", e.CPM)
	}
	if e.Frequency != domain.StatusWarn {
		t.Errorf("Frequency = %q, want atencion", e.Frequency)
	}
	if e.ROAS != domain.StatusNotApplicable {
		t.Errorf("ROAS = %q, want no_aplica", e.ROAS)
	}
}

func TestEvaluateFor_EngagementFewImpressionsIsInsufficient(t *testing.T) {
	m := domain.Metrics{Spend: 100, Impressions: 300}

	e := EvaluateFor(m, 30, domain.ObjectiveEngagement, baseThresholds(), baseSufficiency())

	if !e.Insufficient {
		t.Error("300 impresiones no alcanzan para concluir")
	}
}

// Sin clics ni impresiones no hay costo por clic ni CPM: nil, nunca división por cero.
func TestEvaluateFor_NoDeliveryLeavesCostsNil(t *testing.T) {
	e := EvaluateFor(domain.Metrics{Spend: 100}, 30, domain.ObjectiveTraffic, baseThresholds(), baseSufficiency())

	if e.CostPerLinkClick != nil || e.CPM != nil {
		t.Errorf("costos sin entrega deben ser nil, got %v / %v", e.CostPerLinkClick, e.CPM)
	}
}

// Ventas y objetivo desconocido mantienen la evaluación de siempre.
func TestEvaluateFor_SalesAndUnknownMatchEvaluate(t *testing.T) {
	m := domain.Metrics{
		Impressions: 50000, LinkClicks: 1000, LinkCTR: 1.2, Frequency: 2.0,
		Purchases: ptrI(20), Revenue: ptrF(1_600_000), ROAS: ptrF(3.0), CPA: ptrF(40_000),
	}
	want := Evaluate(m, 30, baseThresholds(), baseSufficiency())

	for _, k := range []domain.ObjectiveKind{domain.ObjectiveSales, domain.ObjectiveUnknown} {
		got := EvaluateFor(m, 30, k, baseThresholds(), baseSufficiency())
		if got.ROAS != want.ROAS || got.CPA != want.CPA || got.Insufficient != want.Insufficient {
			t.Errorf("%q: got %+v, want %+v", k, got, want)
		}
		if got.Objective != k {
			t.Errorf("Objective = %q, want %q", got.Objective, k)
		}
	}
}
