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
