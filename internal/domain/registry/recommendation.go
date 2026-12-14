package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// Recommendation es una propuesta de cambio registrada por Duet.
type Recommendation struct {
	ID             int64
	CreatedAt      time.Time
	TargetType     TargetType
	TargetID       string
	Type           Type
	Variable       Variable
	MainValue      string // forma canónica; vacío en recomendaciones anteriores a la migración 00003
	Hypothesis     string
	ExpectedEffect string
	Baseline       Metrics
	CostEstimate   *domain.Money
	Status         Status
	ApprovedBy     string
	ApprovedAt     *time.Time
	RejectedReason string
	Fingerprint    string
}

// NewRecommendationInput son los datos para registrar una recomendación.
// MainValue es el parámetro que cambia (ej. el presupuesto nuevo, el id del
// público, el texto) y sólo se usa para el fingerprint.
type NewRecommendationInput struct {
	TargetType     TargetType
	TargetID       string
	Type           Type
	Variable       Variable
	MainValue      string
	Hypothesis     string
	ExpectedEffect string
	Baseline       Metrics
	CostEstimate   *domain.Money
}

// NewRecommendation valida la entrada y crea la recomendación en estado proposed.
func NewRecommendation(in NewRecommendationInput, now time.Time) (Recommendation, error) {
	if err := validateInput(in); err != nil {
		return Recommendation{}, err
	}
	mainValue, err := CanonicalMainValue(in.Type, in.MainValue)
	if err != nil {
		return Recommendation{}, err
	}
	var cost *domain.Money
	if in.CostEstimate != nil {
		c := *in.CostEstimate
		cost = &c
	}
	return Recommendation{
		CreatedAt:      now,
		TargetType:     in.TargetType,
		TargetID:       strings.TrimSpace(in.TargetID),
		Type:           in.Type,
		Variable:       in.Variable,
		MainValue:      mainValue,
		Hypothesis:     strings.TrimSpace(in.Hypothesis),
		ExpectedEffect: strings.TrimSpace(in.ExpectedEffect),
		Baseline:       in.Baseline.Clone(),
		CostEstimate:   cost,
		Status:         StatusProposed,
		Fingerprint:    Fingerprint(in.Type, strings.TrimSpace(in.TargetID), mainValue),
	}, nil
}

func validateInput(in NewRecommendationInput) error {
	invalid := func(msg string) error { return fmt.Errorf("%w: %s", ErrInvalidRecommendation, msg) }
	switch {
	case !in.TargetType.Valid():
		return invalid("target_type debe ser campaign, adset, ad o account")
	case (in.TargetType == TargetAccount) != in.Type.ActsOnAccount():
		return invalid("target_type account va sólo con type new_audience o new_campaign, y esos dos sólo con account")
	case strings.TrimSpace(in.TargetID) == "":
		return invalid("falta target_id")
	case !in.Type.Valid():
		return invalid(fmt.Sprintf("tipo desconocido %q", in.Type))
	case !in.Variable.Valid():
		return invalid(fmt.Sprintf("variable desconocida %q", in.Variable))
	case !in.Type.Allows(in.Variable):
		return invalid(fmt.Sprintf("el tipo %s no cambia la variable %s", in.Type, in.Variable))
	case in.Type == TypeDuplicate && !duplicateFits(in.TargetType, in.Variable):
		return invalid("duplicate va con target_type ad y variable audience (anuncio a otro conjunto), o con adset y budget (conjunto con sus anuncios)")
	case strings.TrimSpace(in.Hypothesis) == "":
		return invalid("falta la hipótesis")
	case strings.TrimSpace(in.ExpectedEffect) == "":
		return invalid("falta el efecto esperado")
	case in.Baseline == nil:
		return invalid("falta la línea base")
	case in.CostEstimate != nil && in.CostEstimate.Cents < 0:
		return invalid("el costo estimado no puede ser negativo")
	}
	return nil
}

// Fingerprint identifica una idea para no repetirla (DECISIONES.md #6).
func Fingerprint(t Type, targetID, mainValue string) string {
	normalized := strings.ToLower(strings.TrimSpace(mainValue))
	sum := sha256.Sum256([]byte(string(t) + ":" + targetID + ":" + normalized))
	return hex.EncodeToString(sum[:])
}

// Approve marca la recomendación como aprobada. Devuelve una copia.
func (r Recommendation) Approve(by string, at time.Time) (Recommendation, error) {
	if strings.TrimSpace(by) == "" {
		return Recommendation{}, fmt.Errorf("%w: falta quién aprueba", ErrInvalidTransition)
	}
	if err := r.requireStatus(StatusProposed, "aprobar"); err != nil {
		return Recommendation{}, err
	}
	out := r.withStatus(StatusApproved)
	out.ApprovedBy = strings.TrimSpace(by)
	out.ApprovedAt = &at
	return out, nil
}

// Reject marca la recomendación como rechazada. Devuelve una copia.
func (r Recommendation) Reject(reason string) (Recommendation, error) {
	if strings.TrimSpace(reason) == "" {
		return Recommendation{}, fmt.Errorf("%w: falta el motivo del rechazo", ErrInvalidTransition)
	}
	if err := r.requireStatus(StatusProposed, "rechazar"); err != nil {
		return Recommendation{}, err
	}
	out := r.withStatus(StatusRejected)
	out.RejectedReason = strings.TrimSpace(reason)
	return out, nil
}

// MarkExecuted registra que el cambio se aplicó en Meta.
func (r Recommendation) MarkExecuted() (Recommendation, error) {
	if err := r.requireStatus(StatusApproved, "ejecutar"); err != nil {
		return Recommendation{}, err
	}
	return r.withStatus(StatusExecuted), nil
}

// MarkFailed registra que la ejecución falló (antes o después de reservarla).
func (r Recommendation) MarkFailed() (Recommendation, error) {
	if r.Status != StatusApproved && r.Status != StatusExecuted {
		return Recommendation{}, fmt.Errorf("%w: no se puede marcar como fallida una recomendación en estado %s", ErrInvalidTransition, r.Status)
	}
	return r.withStatus(StatusFailed), nil
}

// MarkMeasured registra que el resultado ya se midió.
func (r Recommendation) MarkMeasured() (Recommendation, error) {
	if err := r.requireStatus(StatusExecuted, "medir"); err != nil {
		return Recommendation{}, err
	}
	return r.withStatus(StatusMeasured), nil
}

func (r Recommendation) requireStatus(want Status, action string) error {
	if r.Status != want {
		return fmt.Errorf("%w: no se puede %s una recomendación en estado %s", ErrInvalidTransition, action, r.Status)
	}
	return nil
}

// withStatus copia la recomendación (incluida la línea base) con otro estado.
func (r Recommendation) withStatus(s Status) Recommendation {
	out := r
	out.Baseline = r.Baseline.Clone()
	out.Status = s
	return out
}

// duplicateFits: copiar un anuncio a otro conjunto prueba otro público;
// copiar un conjunto escala con otro presupuesto (DECISIONES.md #41).
func duplicateFits(t TargetType, v Variable) bool {
	return (t == TargetAd && v == VariableAudience) || (t == TargetAdSet && v == VariableBudget)
}
