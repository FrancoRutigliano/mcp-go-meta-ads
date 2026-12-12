package domain

import "time"

// LearningStatus es la fase de aprendizaje de un conjunto de anuncios según
// Meta (learning_stage_info.status). Antes de cualquier análisis hay que
// saberla: mientras el conjunto aprende, el rendimiento todavía no es estable y
// toda conclusión es preliminar.
type LearningStatus string

const (
	// LearningInProgress: el conjunto todavía está aprendiendo.
	LearningInProgress LearningStatus = "LEARNING"
	// LearningSuccess: salió del aprendizaje.
	LearningSuccess LearningStatus = "SUCCESS"
	// LearningLimited: no consigue resultados suficientes para salir del
	// aprendizaje (Meta lo informa como FAIL; en el administrador aparece como
	// "Aprendizaje limitado").
	LearningLimited LearningStatus = "FAIL"
	// LearningUnknown: Meta no informó la fase. Pasa con conjuntos pausados,
	// con creatividad dinámica y en cuentas sin acceso al campo. Es "sin dato",
	// nunca "salió del aprendizaje" (Principio IX).
	LearningUnknown LearningStatus = ""
)

// LearningInfo es la información de aprendizaje de un conjunto.
type LearningInfo struct {
	Status LearningStatus
	// Conversions son los resultados acumulados desde la última edición
	// significativa (la que reinicia el aprendizaje).
	Conversions int64
	// LastSignificantEdit es la fecha de la última edición significativa. Cero
	// si Meta no la informó.
	LastSignificantEdit time.Time
}

// DeliveryConfig es cómo compra Meta la entrega de un conjunto. Hace falta para
// interpretar el costo por resultado: no es lo mismo un CPA con "volumen más
// alto" que con tope de costo. Los valores son los de la Graph API; vacío
// significa que el conjunto no lo define (p. ej. la puja la fija la campaña).
type DeliveryConfig struct {
	BidStrategy      string // bid_strategy
	OptimizationGoal string // optimization_goal
	BillingEvent     string // billing_event
}

// ConclusionsArePreliminary indica si el rendimiento del conjunto todavía no
// alcanza para concluir: está aprendiendo o tiene el aprendizaje limitado.
func (a AdSet) ConclusionsArePreliminary() bool {
	return a.Learning.Status == LearningInProgress || a.Learning.Status == LearningLimited
}

// AdSetQuery parametriza el listado de conjuntos. CampaignID vacío lista los de
// toda la cuenta.
type AdSetQuery struct {
	CampaignID string
}

// AdSetInsight es el rendimiento de un conjunto de anuncios en un período. Es el
// nivel de evaluación correcto cuando la campaña no administra el presupuesto.
type AdSetInsight struct {
	AdSetID      string
	AdSetName    string
	CampaignID   string
	CampaignName string
	Range        DateRange
	Metrics      Metrics
}

// AdSetInsightQuery parametriza el rendimiento por conjunto. CampaignID vacío
// opera sobre toda la cuenta.
type AdSetInsightQuery struct {
	CampaignID string
	Range      DateRange
}
