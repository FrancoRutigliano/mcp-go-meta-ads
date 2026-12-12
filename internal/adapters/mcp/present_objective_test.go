package mcp

import (
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

func evalFor(m domain.Metrics, k domain.ObjectiveKind) app.Evaluation {
	return app.EvaluateFor(m, 30, k, domain.DefaultThresholds(), domain.DefaultSufficiency())
}

func TestMetricsReport_TrafficCampaignIsNotJudgedBySales(t *testing.T) {
	m := domain.Metrics{Spend: 60000, Impressions: 40000, LinkClicks: 600, LinkCTR: 1.5, Frequency: 1.8}

	out := metricsReport(m, evalFor(m, domain.ObjectiveTraffic))

	for _, want := range []string{"Objetivo: Tráfico", "no por ventas", "costo por clic en enlace: $100.00 ARS", "CPM: $1500.00 ARS", "ROAS y CPA no aplican"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"no calculable (sin conversiones)", "Datos insuficientes"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("no debería decir %q en una campaña de tráfico:\n%s", unwanted, out)
		}
	}
}

func TestMetricsReport_NonSalesLowDeliveryWarns(t *testing.T) {
	m := domain.Metrics{Spend: 100, Impressions: 300}

	out := metricsReport(m, evalFor(m, domain.ObjectiveAwareness))

	if !strings.Contains(out, "Poca entrega todavía") {
		t.Errorf("debería avisar poca entrega:\n%s", out)
	}
	if !strings.Contains(out, "costo por clic en enlace: sin clics") {
		t.Errorf("sin clics debe decirlo, no mostrar $0:\n%s", out)
	}
}

func TestMetricsReport_SalesCampaignUnchanged(t *testing.T) {
	m := domain.Metrics{Spend: 1000, Impressions: 5000}

	out := metricsReport(m, evalFor(m, domain.ObjectiveSales))

	if strings.Contains(out, "Objetivo:") {
		t.Errorf("la evaluación por ventas no agrega línea de objetivo:\n%s", out)
	}
	if !strings.Contains(out, "ROAS: no calculable") {
		t.Errorf("ventas sigue mostrando ROAS:\n%s", out)
	}
}

func TestMetricsReport_ExtraMetricsOnlyWhenPresent(t *testing.T) {
	clicks, plays := int64(140), int64(920)
	with := domain.Metrics{OutboundClicks: &clicks, ThruPlays: &plays}
	without := domain.Metrics{}

	outWith := metricsReport(with, evalFor(with, domain.ObjectiveSales))
	outWithout := metricsReport(without, evalFor(without, domain.ObjectiveSales))

	for _, want := range []string{"clics salientes: 140", "reproducciones completas (ThruPlay): 920"} {
		if !strings.Contains(outWith, want) {
			t.Errorf("falta %q en:\n%s", want, outWith)
		}
	}
	if strings.Contains(outWithout, "clics salientes") || strings.Contains(outWithout, "ThruPlay") {
		t.Errorf("sin datos extra no debe mostrar la línea:\n%s", outWithout)
	}
}

func TestMetricsReport_OnlyOneExtraMetric(t *testing.T) {
	plays := int64(50)
	m := domain.Metrics{ThruPlays: &plays}

	out := metricsReport(m, evalFor(m, domain.ObjectiveEngagement))

	if !strings.Contains(out, "reproducciones completas (ThruPlay): 50") || strings.Contains(out, "clics salientes") {
		t.Errorf("sólo debe mostrar ThruPlay:\n%s", out)
	}
}

func TestPerfBlock_NonSalesCampaignSkipsROASVerdict(t *testing.T) {
	m := domain.Metrics{Spend: 60000, Impressions: 40000, LinkClicks: 600, ROAS: ptrFloat(0.5)}
	bp := app.BudgetProposal{Metrics: &m, Eval: evalFor(m, domain.ObjectiveTraffic), Objective: domain.ObjectiveTraffic}

	out := perfBlock(bp)

	if strings.Contains(out, "2x") || strings.Contains(out, "ROAS") {
		t.Errorf("una campaña de tráfico no se juzga por ROAS:\n%s", out)
	}
	for _, want := range []string{"objetivo Tráfico", "costo por clic en enlace $100.00 ARS"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en:\n%s", want, out)
		}
	}
}

func TestObjectiveKindES_AppPromotion(t *testing.T) {
	if got := objectiveKindES(domain.ObjectiveAppPromotion); got != "Promoción de app" {
		t.Errorf("got %q", got)
	}
}

func ptrFloat(v float64) *float64 { return &v }
