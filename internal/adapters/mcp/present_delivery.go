package mcp

import (
	"fmt"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

// formatAdSetPerformance arma el ranking de conjuntos con su contexto de entrega:
// sin la fase de aprendizaje no se puede saber si un número es definitivo.
func formatAdSetPerformance(perf app.AdSetPerformance) string {
	period := periodES(perf.Range)
	if len(perf.Reports) == 0 {
		return fmt.Sprintf("No hubo conjuntos de anuncios con actividad en el período %s.", period)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Rendimiento por conjunto de anuncios %s (de mejor a peor):\n", period)
	if perf.ConfigUnavailable {
		b.WriteString("⚠️ No pude leer la fase de aprendizaje ni la configuración de los conjuntos: tomá estas conclusiones como preliminares.\n")
	}
	for _, r := range perf.Reports {
		name := nameOr(r.Insight.AdSetName, r.Insight.AdSetID)
		if strings.TrimSpace(r.Insight.CampaignName) != "" {
			fmt.Fprintf(&b, "• %s — campaña: %s (id %s)\n", name, r.Insight.CampaignName, r.Insight.AdSetID)
		} else {
			fmt.Fprintf(&b, "• %s (id %s)\n", name, r.Insight.AdSetID)
		}
		switch {
		case r.AdSet != nil:
			b.WriteString(deliveryBlock(*r.AdSet))
		case !perf.ConfigUnavailable:
			b.WriteString("   aprendizaje: sin dato (el conjunto no figura entre los vigentes; puede estar archivado o eliminado)\n")
		}
		b.WriteString(metricsReport(r.Insight.Metrics, r.Eval))
	}
	return strings.TrimRight(b.String(), "\n")
}

// deliveryBlock describe entrega, aprendizaje y configuración de compra.
func deliveryBlock(set domain.AdSet) string {
	var b strings.Builder
	fmt.Fprintf(&b, "   entrega: %s · aprendizaje: %s\n", effectiveStatusES(set.EffectiveStatus), learningES(set.Learning))

	var cfg []string
	if g := set.Delivery.OptimizationGoal; g != "" {
		cfg = append(cfg, "optimiza para "+optimizationGoalES(g))
	}
	if s := set.Delivery.BidStrategy; s != "" {
		cfg = append(cfg, "puja: "+bidStrategyES(s))
	}
	if e := set.Delivery.BillingEvent; e != "" {
		cfg = append(cfg, "cobra "+billingEventES(e))
	}
	if len(cfg) > 0 {
		fmt.Fprintf(&b, "   %s\n", strings.Join(cfg, " · "))
	}

	switch set.Learning.Status {
	case domain.LearningInProgress:
		b.WriteString("   ⚠️ Está en fase de aprendizaje: el rendimiento todavía no es estable y cualquier conclusión es preliminar. Evitá editarlo, porque un cambio grande reinicia el aprendizaje.\n")
	case domain.LearningLimited:
		b.WriteString("   ⚠️ Aprendizaje limitado: no junta resultados suficientes para estabilizarse. Las conclusiones son preliminares; suele pasar con poco presupuesto o un público muy chico.\n")
	}
	return b.String()
}

func learningES(l domain.LearningInfo) string {
	switch l.Status {
	case domain.LearningInProgress:
		return fmt.Sprintf("en aprendizaje (%d resultados desde la última edición importante)", l.Conversions)
	case domain.LearningSuccess:
		return "completo"
	case domain.LearningLimited:
		return "aprendizaje limitado"
	default:
		return "sin dato de Meta"
	}
}

func effectiveStatusES(s string) string {
	switch s {
	case "ACTIVE":
		return "activo"
	case "PAUSED", "ADSET_PAUSED":
		return "pausado"
	case "CAMPAIGN_PAUSED":
		return "frenado (campaña pausada)"
	case "WITH_ISSUES":
		return "con problemas"
	case "IN_PROCESS":
		return "procesándose"
	case "PENDING_REVIEW":
		return "en revisión"
	case "DISAPPROVED":
		return "rechazado"
	case "ARCHIVED":
		return "archivado"
	case "DELETED":
		return "eliminado"
	case "":
		return "sin dato"
	default:
		return s
	}
}

func optimizationGoalES(g string) string {
	switch g {
	case "POST_ENGAGEMENT":
		return "interacción con la publicación"
	case "LINK_CLICKS":
		return "clics en enlace"
	case "LANDING_PAGE_VIEWS":
		return "vistas de la página de destino"
	case "OFFSITE_CONVERSIONS":
		return "conversiones en el sitio"
	case "VALUE":
		return "valor de las compras"
	case "REACH":
		return "alcance"
	case "IMPRESSIONS":
		return "impresiones"
	case "THRUPLAY":
		return "reproducciones de video (ThruPlay)"
	case "PROFILE_VISIT":
		return "visitas al perfil"
	case "CONVERSATIONS":
		return "conversaciones"
	default:
		return g
	}
}

func bidStrategyES(s string) string {
	switch s {
	case "LOWEST_COST_WITHOUT_CAP":
		return "volumen más alto (sin tope)"
	case "LOWEST_COST_WITH_BID_CAP":
		return "tope de puja"
	case "COST_CAP":
		return "tope de costo por resultado"
	case "LOWEST_COST_WITH_MIN_ROAS":
		return "ROAS mínimo"
	default:
		return s
	}
}

func billingEventES(e string) string {
	switch e {
	case "IMPRESSIONS":
		return "por impresiones"
	case "LINK_CLICKS":
		return "por clic en enlace"
	case "THRUPLAY":
		return "por reproducción (ThruPlay)"
	default:
		return "por " + e
	}
}

// formatDailyTrend presenta la serie día por día de cada entidad y las
// fluctuaciones sostenidas del costo por clic en enlace.
func formatDailyTrend(t app.DailyTrend) string {
	period := periodES(t.Range)
	if len(t.Entities) == 0 {
		return fmt.Sprintf("No hubo actividad día por día en el período %s.", period)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Rendimiento día por día de %s %s (los días sin entrega no aparecen):\n", levelES(t.Level), period)
	if t.Truncated {
		b.WriteString("⚠️ La serie está incompleta: Meta devolvió más filas de las que puedo leer de una vez. Acotá el período o pedí una sola campaña, conjunto o anuncio.\n")
	}
	for _, e := range t.Entities {
		fmt.Fprintf(&b, "• %s (id %s) — gasto total $%.2f ARS\n", nameOr(e.EntityName, e.EntityID), e.EntityID, e.TotalSpend)
		for _, d := range e.Days {
			b.WriteString(dayLine(d))
		}
		b.WriteString(fluctuationBlock(e))
	}
	return strings.TrimRight(b.String(), "\n")
}

func dayLine(d domain.DailyPoint) string {
	m := d.Metrics
	cost := "—"
	if m.LinkClicks > 0 {
		cost = fmt.Sprintf("$%.2f", m.Spend/float64(m.LinkClicks))
	}
	line := fmt.Sprintf("   %s: gasto $%.2f · impresiones %d · clics en enlace %d · costo por clic en enlace %s",
		d.Date.Format("02/01"), m.Spend, m.Impressions, m.LinkClicks, cost)
	if m.Purchases != nil {
		line += fmt.Sprintf(" · compras %d", *m.Purchases)
	}
	return line + "\n"
}

func fluctuationBlock(e app.EntityTrend) string {
	if !e.HasBaseline {
		return "   Pocos días con clics en enlace suficientes para saber qué es normal: no se evalúan fluctuaciones.\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "   Costo por clic en enlace de referencia (mediana): $%.2f\n", e.Baseline)
	if len(e.Fluctuations) == 0 {
		b.WriteString("   Sin desvíos sostenidos: las variaciones día a día están dentro de lo normal.\n")
		return b.String()
	}
	for _, f := range e.Fluctuations {
		verb, mark := "subió", "⚠️"
		if f.Direction == app.DirectionDown {
			verb, mark = "bajó", "✅"
		}
		fmt.Fprintf(&b, "   %s Del %s al %s (%d días) el costo por clic en enlace %s un %.0f%% en promedio respecto de lo normal.\n",
			mark, f.From.Format("02/01"), f.To.Format("02/01"), f.Days, verb, abs(f.AvgDeviationPct))
	}
	return b.String()
}

func levelES(l domain.InsightLevel) string {
	switch l {
	case domain.LevelAdSetInsights:
		return "los conjuntos de anuncios"
	case domain.LevelAdInsights:
		return "los anuncios"
	default:
		return "las campañas"
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
