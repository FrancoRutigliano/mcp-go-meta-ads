package registry

import (
	"errors"
	"testing"
	"time"
)

func TestChangeAdStateFirstTime(t *testing.T) {
	now := time.Now()

	rec, h, err := ChangeAdState(nil, "ad1", AdLearning, "recién publicado", now)

	if err != nil {
		t.Fatal(err)
	}
	if rec.State != AdLearning || rec.AdID != "ad1" || !rec.Since.Equal(now) {
		t.Errorf("registro = %+v", rec)
	}
	if h.From != nil || h.To != AdLearning {
		t.Errorf("historial = %+v", h)
	}
}

func TestChangeAdStateKeepsHistory(t *testing.T) {
	first, _, _ := ChangeAdState(nil, "ad1", AdLearning, "nuevo", time.Now())

	next, h, err := ChangeAdState(&first, "ad1", AdWinner, "CPA bajo objetivo", time.Now())

	if err != nil {
		t.Fatal(err)
	}
	if next.State != AdWinner || h.From == nil || *h.From != AdLearning {
		t.Errorf("registro %+v, historial %+v", next, h)
	}
	if next.SpendSinceState.Cents != 0 {
		t.Error("el gasto desde el estado arranca en cero")
	}
}

func TestChangeAdStateRejectsInvalid(t *testing.T) {
	cur, _, _ := ChangeAdState(nil, "ad1", AdLearning, "nuevo", time.Now())
	tests := []struct {
		name string
		do   func() error
	}{
		{"estado desconocido", func() error { _, _, e := ChangeAdState(nil, "ad1", "dormido", "x", time.Now()); return e }},
		{"sin motivo", func() error { _, _, e := ChangeAdState(nil, "ad1", AdLearning, "", time.Now()); return e }},
		{"sin anuncio", func() error { _, _, e := ChangeAdState(nil, " ", AdLearning, "x", time.Now()); return e }},
		{"mismo estado", func() error { _, _, e := ChangeAdState(&cur, "ad1", AdLearning, "x", time.Now()); return e }},
		{"otro anuncio", func() error { _, _, e := ChangeAdState(&cur, "ad2", AdWinner, "x", time.Now()); return e }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.do(); !errors.Is(err, ErrInvalidAdState) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}
