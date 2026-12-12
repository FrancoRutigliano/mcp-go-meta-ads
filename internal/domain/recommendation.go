package domain

import "time"

// Recommendation es una sugerencia de Meta para mejorar el rendimiento de la
// cuenta. Los textos vienen de Meta tal cual; esta capa sólo los transporta.
type Recommendation struct {
	Type         string    // tipo de recomendación (BUDGET_LIMITED, CREATIVE_FATIGUE, ...)
	Stage        string    // momento: pre_create_guidance, mid_flight_recommendation, ...
	Body         string    // explicación de Meta
	LiftEstimate string    // mejora estimada, en texto de Meta
	ScoreLift    string    // puntos que suma al puntaje de oportunidad; vacío si no vino
	ObjectIDs    []string  // campañas, conjuntos o anuncios a los que aplica
	URL          string    // enlace al Administrador de anuncios
	CreatedAt    time.Time // cero si Meta no la fechó
}
