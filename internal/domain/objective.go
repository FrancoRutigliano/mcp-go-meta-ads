package domain

// ObjectiveKind agrupa los objetivos de campaña de Meta (los nuevos OUTCOME_* y
// los heredados) según qué resultado hay que medir para evaluarlas.
type ObjectiveKind string

const (
	ObjectiveSales      ObjectiveKind = "ventas"
	ObjectiveTraffic    ObjectiveKind = "trafico"
	ObjectiveEngagement ObjectiveKind = "interaccion"
	ObjectiveAwareness  ObjectiveKind = "reconocimiento"
	ObjectiveLeads      ObjectiveKind = "clientes_potenciales"
	// ObjectiveAppPromotion son las instalaciones y el uso de una app.
	ObjectiveAppPromotion ObjectiveKind = "promocion_app"
	ObjectiveUnknown      ObjectiveKind = ""
)

var objectiveKinds = map[string]ObjectiveKind{
	"OUTCOME_SALES":         ObjectiveSales,
	"CONVERSIONS":           ObjectiveSales,
	"PRODUCT_CATALOG_SALES": ObjectiveSales,
	"OUTCOME_TRAFFIC":       ObjectiveTraffic,
	"LINK_CLICKS":           ObjectiveTraffic,
	"OUTCOME_ENGAGEMENT":    ObjectiveEngagement,
	"POST_ENGAGEMENT":       ObjectiveEngagement,
	"MESSAGES":              ObjectiveEngagement,
	"VIDEO_VIEWS":           ObjectiveEngagement,
	"OUTCOME_AWARENESS":     ObjectiveAwareness,
	"REACH":                 ObjectiveAwareness,
	"BRAND_AWARENESS":       ObjectiveAwareness,
	"OUTCOME_LEADS":         ObjectiveLeads,
	"LEAD_GENERATION":       ObjectiveLeads,
	"OUTCOME_APP_PROMOTION": ObjectiveAppPromotion,
	"APP_INSTALLS":          ObjectiveAppPromotion,
	"STORE_VISITS":          ObjectiveAwareness,
	"LOCAL_AWARENESS":       ObjectiveAwareness,
	"PAGE_LIKES":            ObjectiveEngagement,
	"EVENT_RESPONSES":       ObjectiveEngagement,
}

// ObjectiveKindOf traduce el objetivo crudo de Meta. Un valor que no conocemos
// es ObjectiveUnknown, nunca un error: Meta agrega objetivos sin aviso.
func ObjectiveKindOf(raw string) ObjectiveKind {
	return objectiveKinds[raw]
}

// SeeksSales indica si la campaña se juzga por ROAS y CPA. El objetivo
// desconocido también: es el criterio que se usaba antes de distinguirlos.
func (k ObjectiveKind) SeeksSales() bool {
	return k == ObjectiveSales || k == ObjectiveUnknown
}
