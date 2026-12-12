package mcp

import (
	"fmt"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

// formatRecommendations arma la respuesta de get_recommendations.
func formatRecommendations(rep app.RecommendationReport) string {
	var b strings.Builder
	b.WriteString(scoreLine(rep))
	if len(rep.Items) == 0 {
		b.WriteString("Meta no tiene recomendaciones para la cuenta en este momento. Puede ser porque no hay campañas activas o porque Meta no encontró cambios que mejoren el rendimiento.")
		return b.String()
	}

	fmt.Fprintf(&b, "Recomendaciones de Meta (%d):\n", len(rep.Items))
	for _, r := range rep.Items {
		b.WriteString(recommendationBlock(r, rep.CampaignNames))
	}
	b.WriteString("Para aplicar una recomendación, hacelo desde el Administrador de anuncios: este servidor sólo las muestra.")
	return b.String()
}

func scoreLine(rep app.RecommendationReport) string {
	switch {
	case rep.ScoreUnavailable:
		return "Puntaje de oportunidad: no lo pude leer.\n"
	case rep.Score == nil:
		return "Puntaje de oportunidad: sin puntaje (Meta no lo informa para la cuenta).\n"
	default:
		return fmt.Sprintf("Puntaje de oportunidad: %.0f/100 (sube a medida que aplicás las recomendaciones).\n", *rep.Score)
	}
}

func recommendationBlock(r domain.Recommendation, names map[string]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "• %s", recommendationTypeES(r.Type))
	if r.Body != "" {
		fmt.Fprintf(&b, ": %s", r.Body)
	}
	b.WriteString("\n")
	if impact := impactText(r); impact != "" {
		fmt.Fprintf(&b, "   impacto estimado: %s\n", impact)
	}
	if len(r.ObjectIDs) > 0 {
		fmt.Fprintf(&b, "   aplica a: %s\n", targetsText(r.ObjectIDs, names))
	}
	if r.URL != "" {
		fmt.Fprintf(&b, "   ver en el Administrador de anuncios: %s\n", r.URL)
	}
	return b.String()
}

func impactText(r domain.Recommendation) string {
	var parts []string
	if r.LiftEstimate != "" {
		parts = append(parts, r.LiftEstimate)
	}
	if r.ScoreLift != "" {
		parts = append(parts, fmt.Sprintf("+%s puntos al puntaje de oportunidad", r.ScoreLift))
	}
	return strings.Join(parts, " · ")
}

// targetsText nombra las campañas conocidas. El resto son conjuntos o anuncios
// (o campañas cuyo nombre no se pudo leer): se muestra el id.
func targetsText(ids []string, names map[string]string) string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if name, ok := names[id]; ok && name != "" {
			out = append(out, fmt.Sprintf("campaña %s", name))
			continue
		}
		out = append(out, fmt.Sprintf("un conjunto o anuncio (id %s)", id))
	}
	return strings.Join(out, ", ")
}

var recommendationTypes = map[string]string{
	"BUDGET_LIMITED":                      "Presupuesto limitado",
	"CREATIVE_FATIGUE":                    "Fatiga del creativo",
	"CREATIVE_LIMITED":                    "Pocos creativos",
	"FRAGMENTATION":                       "Estructura fragmentada (muchos conjuntos chicos)",
	"AUTOMATIC_PLACEMENTS":                "Usar ubicaciones automáticas",
	"ADVANTAGE_PLUS_AUDIENCE":             "Usar el público Advantage+",
	"SCALE_GOOD_CAMPAIGN":                 "Escalar una campaña que rinde",
	"DELIVERY_ERROR":                      "Error de entrega",
	"PIXEL_UPSELL":                        "Mejorar el uso del píxel",
	"OFFSITE_CONVERSION":                  "Optimizar por conversiones",
	"MULTI_TEXT":                          "Probar varios textos",
	"MUSIC":                               "Agregar música",
	"MIXED_FORMATS":                       "Combinar formatos",
	"LANDING_PAGE_VIEW_OPTIMIZATION_GOAL": "Optimizar por visitas a la página",
	"VALUE_OPTIMIZATION_GOAL":             "Optimizar por valor de compra",
	"PARTNERSHIP_ADS":                     "Anuncios con socios",
}

// recommendationTypeES traduce los tipos conocidos; los nuevos se muestran
// legibles en vez de en mayúsculas con guiones bajos.
func recommendationTypeES(t string) string {
	if es, ok := recommendationTypes[t]; ok {
		return es
	}
	return strings.ToLower(strings.ReplaceAll(t, "_", " "))
}
