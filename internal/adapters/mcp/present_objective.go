package mcp

import (
	"fmt"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

// nonSalesReport muestra una campaña que no busca ventas por el resultado que
// sí busca, sin el ROAS ni el CPA que la harían parecer un fracaso.
func nonSalesReport(m domain.Metrics, e app.Evaluation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "   Objetivo: %s · se evalúa por %s, no por ventas\n",
		objectiveKindES(e.Objective), objectiveMeasureES(e.Objective))
	fmt.Fprintf(&b, "   costo por clic en enlace: %s · CPM: %s\n",
		optionalMoney(e.CostPerLinkClick, "sin clics"), optionalMoney(e.CPM, "sin impresiones"))
	fmt.Fprintf(&b, "   CTR enlace: %s · frecuencia: %s · ROAS y CPA no aplican\n",
		linkCTRText(m, e), freqText(m, e))
	if e.Insufficient {
		b.WriteString("   ⚠️ Poca entrega todavía para sacar conclusiones sobre esta campaña.\n")
	}
	return b.String()
}

// nonSalesPerfBlock resume el rendimiento de una campaña que no busca ventas
// para decidir su presupuesto: sin el veredicto de ROAS, que no le aplica.
func nonSalesPerfBlock(bp app.BudgetProposal) string {
	var b strings.Builder
	fmt.Fprintf(&b, "• Rendimiento %s (objetivo %s): gasto %s · costo por clic en enlace %s · CPM %s\n",
		periodES(bp.Period), objectiveKindES(bp.Eval.Objective),
		formatMoney(domain.MoneyFromPesos(bp.Metrics.Spend)),
		optionalMoney(bp.Eval.CostPerLinkClick, "sin clics"), optionalMoney(bp.Eval.CPM, "sin impresiones"))
	if bp.Eval.Insufficient {
		b.WriteString("  ⚠️ Son muy pocos datos para afirmar que convenga este cambio. Podés confirmarlo igual, pero es una apuesta.\n")
	}
	return b.String()
}

// extraMetricsLine muestra clics salientes y ThruPlay sólo si Meta los informó.
func extraMetricsLine(m domain.Metrics) string {
	var parts []string
	if m.OutboundClicks != nil {
		parts = append(parts, fmt.Sprintf("clics salientes: %d", *m.OutboundClicks))
	}
	if m.ThruPlays != nil {
		parts = append(parts, fmt.Sprintf("reproducciones completas (ThruPlay): %d", *m.ThruPlays))
	}
	if len(parts) == 0 {
		return ""
	}
	return "   " + strings.Join(parts, " · ") + "\n"
}

func optionalMoney(v *float64, missing string) string {
	if v == nil {
		return missing
	}
	return fmt.Sprintf("$%.2f ARS", *v)
}

func objectiveKindES(k domain.ObjectiveKind) string {
	switch k {
	case domain.ObjectiveTraffic:
		return "Tráfico"
	case domain.ObjectiveEngagement:
		return "Interacción"
	case domain.ObjectiveAwareness:
		return "Reconocimiento"
	case domain.ObjectiveLeads:
		return "Clientes potenciales"
	case domain.ObjectiveAppPromotion:
		return "Promoción de app"
	default:
		return "Ventas"
	}
}

func objectiveMeasureES(k domain.ObjectiveKind) string {
	switch k {
	case domain.ObjectiveTraffic:
		return "clics en enlace"
	case domain.ObjectiveAwareness:
		return "alcance e impresiones"
	default:
		return "entrega e interacción"
	}
}
