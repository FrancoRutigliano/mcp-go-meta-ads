package registry

import (
	"fmt"
	"strings"
	"time"
)

// LearningStatus indica si una lección sigue vigente.
type LearningStatus string

const (
	LearningActive    LearningStatus = "active"
	LearningDiscarded LearningStatus = "discarded"
)

// maxContradictions: una lección contradicha dos veces se descarta (sección 8).
// Las lecciones de mails (maillearning) siguen las mismas reglas: si se cambia
// el promedio o las contradicciones acá, revisar allá.
const maxContradictions = 2

// Learning es una lección aprendida sobre una variable.
type Learning struct {
	ID             int64
	Variable       Variable
	Statement      string
	EvidenceIDs    []int64
	EffectPctAvg   float64
	NTests         int
	Confidence     float64
	Contradictions int
	Status         LearningStatus
	LastUpdated    time.Time
}

// NewLearning crea una lección a partir de una o más pruebas.
func NewLearning(v Variable, statement string, evidence []int64, effectPct, confidence float64, now time.Time) (Learning, error) {
	invalid := func(msg string) error { return fmt.Errorf("%w: %s", ErrInvalidLearning, msg) }
	switch {
	case !v.Valid():
		return Learning{}, invalid(fmt.Sprintf("variable desconocida %q", v))
	case strings.TrimSpace(statement) == "":
		return Learning{}, invalid("falta el enunciado")
	case len(evidence) == 0:
		return Learning{}, invalid("falta la evidencia")
	}
	if err := validConfidence(confidence); err != nil {
		return Learning{}, err
	}
	ids := uniqueIDs(nil, evidence)
	return Learning{
		Variable:     v,
		Statement:    strings.TrimSpace(statement),
		EvidenceIDs:  ids,
		EffectPctAvg: round2(effectPct),
		NTests:       len(ids),
		Confidence:   confidence,
		Status:       LearningActive,
		LastUpdated:  now,
	}, nil
}

// AddEvidence suma pruebas nuevas: recalcula el promedio y cuenta contradicciones.
// Una prueba contradice cuando su efecto tiene el signo opuesto al promedio.
func (l Learning) AddEvidence(evidence []int64, effectPct, confidence float64, now time.Time) (Learning, error) {
	if l.Status == LearningDiscarded {
		return Learning{}, fmt.Errorf("%w: la lección está descartada", ErrInvalidLearning)
	}
	if err := validConfidence(confidence); err != nil {
		return Learning{}, err
	}
	fresh := uniqueIDs(l.EvidenceIDs, evidence)
	if len(fresh) == 0 {
		return Learning{}, fmt.Errorf("%w: la evidencia ya estaba registrada", ErrInvalidLearning)
	}
	out := l
	out.EvidenceIDs = append(append([]int64{}, l.EvidenceIDs...), fresh...)
	k := float64(len(fresh))
	n := float64(l.NTests)
	out.EffectPctAvg = round2((l.EffectPctAvg*n + effectPct*k) / (n + k))
	out.NTests = l.NTests + len(fresh)
	out.Confidence = confidence
	out.LastUpdated = now
	if contradicts(l.EffectPctAvg, effectPct) {
		out.Contradictions++
	}
	if out.Contradictions >= maxContradictions {
		out.Status = LearningDiscarded
	}
	return out, nil
}

func contradicts(avg, effect float64) bool {
	return (avg > 0 && effect < 0) || (avg < 0 && effect > 0)
}

func validConfidence(c float64) error {
	if c < 0 || c > 1 {
		return fmt.Errorf("%w: la confianza va de 0 a 1", ErrInvalidLearning)
	}
	return nil
}

// uniqueIDs devuelve los ids de add que no están en have, sin repetidos.
func uniqueIDs(have, add []int64) []int64 {
	seen := make(map[int64]bool, len(have)+len(add))
	for _, id := range have {
		seen[id] = true
	}
	var out []int64
	for _, id := range add {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}
