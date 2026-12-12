package app

import "github.com/mashats/meta-ads-manager/internal/domain"

// Evaluation es el resultado de comparar las métricas de una campaña/segmento
// contra los umbrales de negocio (Principio VIII), respetando la suficiencia de
// muestra (Principio IX). La capa de presentación lo traduce a íconos/español.
type Evaluation struct {
	ROAS       domain.MetricStatus
	CPA        domain.MetricStatus
	LinkCTR    domain.MetricStatus
	Frequency  domain.MetricStatus
	TicketUsed float64 // ticket aplicado para comparar el CPA
	// Insufficient indica que la muestra no alcanza para concluir sobre el
	// resultado que busca la campaña (compras, clics o entrega).
	Insufficient bool

	// Objective es el tipo de objetivo con el que se evaluó.
	Objective domain.ObjectiveKind
	// Costos del resultado para objetivos que no son ventas. nil = sin clics o
	// sin impresiones: no calculable, nunca una división por cero.
	CostPerLinkClick *float64
	CPM              *float64
}

// Evaluate aplica umbrales y política de suficiencia a un conjunto de métricas,
// juzgándolas por ventas. days es la cantidad de días del período.
func Evaluate(m domain.Metrics, days int, th domain.Thresholds, su domain.SufficiencyPolicy) Evaluation {
	return EvaluateFor(m, days, domain.ObjectiveUnknown, th, su)
}

// EvaluateFor evalúa según el objetivo de la campaña. Las que no buscan ventas
// no se juzgan por ROAS ni CPA: se miden por clics en enlace o por entrega.
func EvaluateFor(m domain.Metrics, days int, objective domain.ObjectiveKind, th domain.Thresholds, su domain.SufficiencyPolicy) Evaluation {
	if objective.SeeksSales() {
		e := evaluateSales(m, days, th, su)
		e.Objective = objective
		return e
	}
	return evaluateNonSales(m, objective, th, su)
}

// evaluateNonSales mide el resultado propio del objetivo. Tráfico necesita
// clics en enlace suficientes; el resto, impresiones suficientes. Por eso una
// campaña de reconocimiento puede tener muestra suficiente y, a la vez, el CTR de
// enlace "sin datos": con pocos clics la tasa no es confiable, pero el
// reconocimiento no se juzga por clics.
func evaluateNonSales(m domain.Metrics, objective domain.ObjectiveKind, th domain.Thresholds, su domain.SufficiencyPolicy) Evaluation {
	rateSufficient := m.Impressions >= su.MinImpressions && m.LinkClicks >= su.MinLinkClicks
	sufficient := m.Impressions >= su.MinImpressions
	if objective == domain.ObjectiveTraffic {
		sufficient = rateSufficient
	}
	return Evaluation{
		ROAS:             domain.StatusNotApplicable,
		CPA:              domain.StatusNotApplicable,
		LinkCTR:          linkCTRStatus(m, th, rateSufficient),
		Frequency:        frequencyStatus(m, th, su),
		Insufficient:     !sufficient,
		Objective:        objective,
		CostPerLinkClick: ratio(m.Spend, float64(m.LinkClicks), 1),
		CPM:              ratio(m.Spend, float64(m.Impressions), cpmUnit),
	}
}

// cpmUnit es la base del costo por mil impresiones.
const cpmUnit = 1000

// ratio devuelve num/den*scale, o nil si den no es positivo.
func ratio(num, den, scale float64) *float64 {
	if den <= 0 {
		return nil
	}
	v := num / den * scale
	return &v
}

// evaluateSales es la evaluación por ventas: ROAS, CPA y suficiencia de compras.
func evaluateSales(m domain.Metrics, days int, th domain.Thresholds, su domain.SufficiencyPolicy) Evaluation {
	// ¿Hay suficiente muestra de conversión para concluir ROAS/CPA?
	convSufficient := m.Purchases != nil && *m.Purchases >= su.MinPurchases && days >= su.MinDays

	// ¿Hay suficiente entrega para evaluar tasas de enlace?
	rateSufficient := m.Impressions >= su.MinImpressions && m.LinkClicks >= su.MinLinkClicks

	ticket := effectiveTicket(m, th)

	return Evaluation{
		ROAS:         roasStatus(m, th, convSufficient),
		CPA:          cpaStatus(m, ticket, convSufficient),
		LinkCTR:      linkCTRStatus(m, th, rateSufficient),
		Frequency:    frequencyStatus(m, th, su),
		TicketUsed:   ticket,
		Insufficient: !convSufficient,
	}
}

// effectiveTicket deriva el ticket de facturación÷compras cuando hay datos; si
// no, cae al default de negocio (≈80.000 ARS), que siempre está disponible.
func effectiveTicket(m domain.Metrics, th domain.Thresholds) float64 {
	if m.Revenue != nil && m.Purchases != nil && *m.Purchases > 0 {
		return *m.Revenue / float64(*m.Purchases)
	}
	return th.AvgTicket
}

func roasStatus(m domain.Metrics, th domain.Thresholds, convSufficient bool) domain.MetricStatus {
	if m.ROAS == nil || !convSufficient {
		return domain.StatusNoData
	}
	if *m.ROAS >= th.MinROAS {
		return domain.StatusOK
	}
	return domain.StatusBad
}

func cpaStatus(m domain.Metrics, ticket float64, convSufficient bool) domain.MetricStatus {
	if m.CPA == nil || !convSufficient || ticket <= 0 {
		return domain.StatusNoData
	}
	if *m.CPA <= ticket {
		return domain.StatusOK
	}
	return domain.StatusBad
}

// linkCTRStatus evalúa el CTR de enlace. Sólo alerta cuando es BAJO: un CTR alto
// significa que el anuncio engancha, y marcarlo como problema haría desconfiar de
// las campañas que mejor funcionan. No hay techo.
func linkCTRStatus(m domain.Metrics, th domain.Thresholds, rateSufficient bool) domain.MetricStatus {
	if !rateSufficient {
		return domain.StatusNoData
	}
	if m.LinkCTR < th.LinkCTRMin {
		return domain.StatusWarn
	}
	return domain.StatusOK
}

func frequencyStatus(m domain.Metrics, th domain.Thresholds, su domain.SufficiencyPolicy) domain.MetricStatus {
	if m.Impressions < su.MinImpressions {
		return domain.StatusNoData
	}
	if m.Frequency <= th.MaxFrequency {
		return domain.StatusOK
	}
	return domain.StatusWarn
}
