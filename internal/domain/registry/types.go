// Package registry modela el registro compartido del sistema de anuncios:
// recomendaciones, resultados, lecciones, estados de anuncios y freno de gasto
// (docs/ORQUESTACION.md, secciones 5.5 y 6). Es lógica pura: no conoce la base
// de datos ni Meta.
package registry

// TargetType es el nivel de Meta sobre el que actúa una recomendación.
type TargetType string

const (
	TargetCampaign TargetType = "campaign"
	TargetAdSet    TargetType = "adset"
	TargetAd       TargetType = "ad"
	// TargetAccount: la cuenta publicitaria (target_id "act_..."). Sólo para
	// crear públicos y campañas, que no son de ninguna campaña (DECISIONES.md
	// #38 y #43).
	TargetAccount TargetType = "account"
)

// Valid indica si el nivel está soportado.
func (t TargetType) Valid() bool {
	return t == TargetCampaign || t == TargetAdSet || t == TargetAd || t == TargetAccount
}

// Variable es la única cosa que cambia una prueba (regla de oro, sección 8).
type Variable string

const (
	VariableAudience Variable = "audience"
	VariableCopy     Variable = "copy"
	VariableCreative Variable = "creative"
	VariableVoice    Variable = "voice"
	VariableBudget   Variable = "budget"
	VariableStatus   Variable = "status"
)

var validVariables = map[Variable]bool{
	VariableAudience: true, VariableCopy: true, VariableCreative: true,
	VariableVoice: true, VariableBudget: true, VariableStatus: true,
}

// Valid indica si la variable está soportada.
func (v Variable) Valid() bool { return validVariables[v] }

// Type es el tipo de cambio que propone una recomendación.
type Type string

const (
	TypePause          Type = "pause"
	TypeActivate       Type = "activate"
	TypeBudgetUp       Type = "budget_up"
	TypeBudgetDown     Type = "budget_down"
	TypeNewCampaign    Type = "new_campaign"
	TypeNewAd          Type = "new_ad"
	TypeNewVariant     Type = "new_variant"
	TypeAudienceChange Type = "audience_change"
	TypeCopyChange     Type = "copy_change"
	TypeKeep           Type = "keep"
	// TypeNewAudience: crear un público personalizado o similar. No gasta ni
	// cambia lo que se entrega hasta que un conjunto lo use.
	TypeNewAudience Type = "new_audience"
	// TypeDuplicate: copiar un anuncio a otro conjunto (cambia el público) o
	// un conjunto con sus anuncios (escala con otro presupuesto). La copia nace
	// pausada (DECISIONES.md #41).
	TypeDuplicate Type = "duplicate"
)

// allowedVariables fija qué variable puede declarar cada tipo. Un tipo sin
// entrada (nil) acepta cualquier variable válida: "mantener" no cambia nada.
var allowedVariables = map[Type][]Variable{
	TypePause:          {VariableStatus},
	TypeActivate:       {VariableStatus},
	TypeBudgetUp:       {VariableBudget},
	TypeBudgetDown:     {VariableBudget},
	TypeNewAd:          {VariableCreative},
	TypeNewVariant:     {VariableCreative, VariableVoice},
	TypeAudienceChange: {VariableAudience},
	TypeCopyChange:     {VariableCopy},
	TypeNewAudience:    {VariableAudience},
	TypeDuplicate:      {VariableAudience, VariableBudget},
	// Una campaña nueva nace pausada y se aprueba por su presupuesto diario
	// (DECISIONES.md #43).
	TypeNewCampaign: {VariableBudget},
	TypeKeep:        nil,
}

// ActsOnAccount indica si el tipo crea algo en la cuenta (target_type
// account) en vez de cambiar una campaña, un conjunto o un anuncio.
func (t Type) ActsOnAccount() bool { return t == TypeNewAudience || t == TypeNewCampaign }

// Valid indica si el tipo está soportado.
func (t Type) Valid() bool {
	_, ok := allowedVariables[t]
	return ok
}

// Allows indica si el tipo puede declarar esa variable como la que cambia.
func (t Type) Allows(v Variable) bool {
	if !t.Valid() || !v.Valid() {
		return false
	}
	allowed := allowedVariables[t]
	if allowed == nil {
		return true
	}
	for _, a := range allowed {
		if a == v {
			return true
		}
	}
	return false
}

// Status es el estado de una recomendación en su ciclo de vida.
type Status string

const (
	StatusProposed Status = "proposed"
	StatusApproved Status = "approved"
	StatusRejected Status = "rejected"
	StatusExecuted Status = "executed"
	StatusMeasured Status = "measured"
	StatusFailed   Status = "failed"
)

// Metrics son métricas numéricas por nombre (ej. "ctr", "cpa").
type Metrics map[string]float64

// Clone devuelve una copia independiente.
func (m Metrics) Clone() Metrics {
	if m == nil {
		return nil
	}
	out := make(Metrics, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
