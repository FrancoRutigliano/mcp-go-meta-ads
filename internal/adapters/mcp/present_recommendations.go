package mcp

import (
	"strings"
)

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
