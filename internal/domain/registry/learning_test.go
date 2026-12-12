package registry

import (
	"errors"
	"testing"
	"time"
)

func TestNewLearning(t *testing.T) {
	now := time.Now()

	l, err := NewLearning(VariableCreative, "Playa rinde más que estudio", []int64{1, 2}, 35, 0.6, now)

	if err != nil {
		t.Fatal(err)
	}
	if l.NTests != 2 || l.EffectPctAvg != 35 || l.Status != LearningActive {
		t.Errorf("lección mal creada: %+v", l)
	}
}

func TestNewLearningRejectsInvalid(t *testing.T) {
	tests := []struct {
		name string
		do   func() error
	}{
		{"variable inválida", func() error { _, e := NewLearning("horario", "x", []int64{1}, 1, 0.5, time.Now()); return e }},
		{"sin enunciado", func() error { _, e := NewLearning(VariableCopy, " ", []int64{1}, 1, 0.5, time.Now()); return e }},
		{"sin evidencia", func() error { _, e := NewLearning(VariableCopy, "x", nil, 1, 0.5, time.Now()); return e }},
		{"confianza mayor a 1", func() error { _, e := NewLearning(VariableCopy, "x", []int64{1}, 1, 1.5, time.Now()); return e }},
		{"confianza negativa", func() error { _, e := NewLearning(VariableCopy, "x", []int64{1}, 1, -0.1, time.Now()); return e }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.do(); !errors.Is(err, ErrInvalidLearning) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestAddEvidenceRecomputesAverage(t *testing.T) {
	l, _ := NewLearning(VariableCreative, "Playa rinde más", []int64{1}, 30, 0.4, time.Now())

	updated, err := l.AddEvidence([]int64{2}, 40, 0.6, time.Now())

	if err != nil {
		t.Fatal(err)
	}
	if updated.NTests != 2 || updated.EffectPctAvg != 35 || updated.Confidence != 0.6 {
		t.Errorf("lección = %+v", updated)
	}
	if len(l.EvidenceIDs) != 1 {
		t.Error("AddEvidence no debe modificar el original")
	}
}

func TestAddEvidenceIgnoresRepeatedIDs(t *testing.T) {
	l, _ := NewLearning(VariableCreative, "x", []int64{1}, 30, 0.4, time.Now())

	if _, err := l.AddEvidence([]int64{1}, 30, 0.4, time.Now()); !errors.Is(err, ErrInvalidLearning) {
		t.Fatalf("repetir evidencia debería fallar, error = %v", err)
	}
}

func TestTwoContradictionsDiscardTheLearning(t *testing.T) {
	l, _ := NewLearning(VariableAudience, "Mujeres 25-44 compran más", []int64{1}, 20, 0.5, time.Now())

	once, _ := l.AddEvidence([]int64{2}, -15, 0.4, time.Now())
	if once.Contradictions != 1 || once.Status != LearningActive {
		t.Fatalf("tras una contradicción: %+v", once)
	}
	twice, _ := once.AddEvidence([]int64{3}, -30, 0.3, time.Now())

	if twice.Contradictions != 2 || twice.Status != LearningDiscarded {
		t.Errorf("tras dos contradicciones: %+v", twice)
	}
	if _, err := twice.AddEvidence([]int64{4}, 10, 0.5, time.Now()); !errors.Is(err, ErrInvalidLearning) {
		t.Error("una lección descartada no acepta más evidencia")
	}
}
