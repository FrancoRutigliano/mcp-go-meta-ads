package mcp

import (
	"fmt"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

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
