package registry

import (
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func validInput() NewRecommendationInput {
	return NewRecommendationInput{
		TargetType:     TargetAd,
		TargetID:       "123",
		Type:           TypeCopyChange,
		Variable:       VariableCopy,
		MainValue:      `{"primary_text":"Nuevo texto de verano"}`,
		Hypothesis:     "Un gancho de playa sube el CTR",
		ExpectedEffect: "CTR +20 %",
		Baseline:       Metrics{"ctr": 1.2, "cpa": 9000},
	}
}

func TestNewRecommendationAcceptsValidInput(t *testing.T) {
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)

	r, err := NewRecommendation(validInput(), now)

	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if r.Status != StatusProposed {
		t.Errorf("estado = %q, quería proposed", r.Status)
	}
	if r.Fingerprint != Fingerprint(TypeCopyChange, "123", `{"primary_text":"Nuevo texto de verano"}`) {
		t.Errorf("fingerprint mal calculado: %q", r.Fingerprint)
	}
	if !r.CreatedAt.Equal(now) {
		t.Errorf("created_at = %v", r.CreatedAt)
	}
}

func TestNewRecommendationKeepsCanonicalMainValue(t *testing.T) {
	// Franco tiene que ver en la página de aprobación el valor exacto que
	// después comparan los frenos (ej. el presupuesto nuevo).
	in := validInput()
	in.Type, in.Variable, in.MainValue = TypeBudgetUp, VariableBudget, "12000"

	r, err := NewRecommendation(in, time.Now())

	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if r.MainValue != "12000.00" {
		t.Errorf("main_value = %q, quería 12000.00", r.MainValue)
	}
}

func TestNewRecommendationRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*NewRecommendationInput)
	}{
		{"tipo de objetivo inválido", func(in *NewRecommendationInput) { in.TargetType = "cuenta" }},
		{"sin id de objetivo", func(in *NewRecommendationInput) { in.TargetID = " " }},
		{"tipo inválido", func(in *NewRecommendationInput) { in.Type = "duplicar" }},
		{"variable inválida", func(in *NewRecommendationInput) { in.Variable = "horario" }},
		{"variable que no corresponde al tipo", func(in *NewRecommendationInput) { in.Variable = VariableBudget }},
		{"sin hipótesis", func(in *NewRecommendationInput) { in.Hypothesis = "" }},
		{"sin efecto esperado", func(in *NewRecommendationInput) { in.ExpectedEffect = "" }},
		{"sin línea base", func(in *NewRecommendationInput) { in.Baseline = nil }},
		{"costo negativo", func(in *NewRecommendationInput) { c := domain.Money{Cents: -1}; in.CostEstimate = &c }},
		{"duplicar una campaña", func(in *NewRecommendationInput) {
			in.TargetType, in.Type, in.Variable, in.MainValue = TargetCampaign, TypeDuplicate, VariableBudget, "123"
		}},
		{"duplicar un anuncio declarando presupuesto", func(in *NewRecommendationInput) {
			in.Type, in.Variable, in.MainValue = TypeDuplicate, VariableBudget, "123"
		}},
		{"duplicar un conjunto declarando público", func(in *NewRecommendationInput) {
			in.TargetType, in.Type, in.Variable, in.MainValue = TargetAdSet, TypeDuplicate, VariableAudience, "123"
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := validInput()
			tt.mutate(&in)

			_, err := NewRecommendation(in, time.Now())

			if !errors.Is(err, ErrInvalidRecommendation) {
				t.Fatalf("error = %v, quería ErrInvalidRecommendation", err)
			}
		})
	}
}

func TestTypeVariableCompatibility(t *testing.T) {
	tests := []struct {
		typ  Type
		v    Variable
		want bool
	}{
		{TypePause, VariableStatus, true},
		{TypeActivate, VariableStatus, true},
		{TypeBudgetUp, VariableBudget, true},
		{TypeBudgetDown, VariableBudget, true},
		{TypeBudgetUp, VariableCopy, false},
		{TypeAudienceChange, VariableAudience, true},
		{TypeCopyChange, VariableCopy, true},
		{TypeNewVariant, VariableCreative, true},
		{TypeNewVariant, VariableVoice, true},
		{TypeNewVariant, VariableBudget, false},
		{TypeNewAd, VariableCreative, true},
		{TypeNewCampaign, VariableBudget, true},
		{TypeNewCampaign, VariableAudience, false},
		{TypeKeep, VariableBudget, true},
		{TypeDuplicate, VariableAudience, true},
		{TypeDuplicate, VariableBudget, true},
		{TypeDuplicate, VariableCopy, false},
		{TypeDuplicate, VariableStatus, false},
	}
	for _, tt := range tests {
		if got := tt.typ.Allows(tt.v); got != tt.want {
			t.Errorf("%s.Allows(%s) = %v, quería %v", tt.typ, tt.v, got, tt.want)
		}
	}
}

func TestFingerprintNormalizesMainValue(t *testing.T) {
	a := Fingerprint(TypeAudienceChange, "9", "Público A")
	b := Fingerprint(TypeAudienceChange, "9", "  público a ")
	c := Fingerprint(TypeAudienceChange, "9", "Público B")

	if a != b {
		t.Error("el mismo valor con otro formato debería dar el mismo fingerprint")
	}
	if a == c {
		t.Error("valores distintos deberían dar fingerprints distintos")
	}
	if len(a) != 64 {
		t.Errorf("se esperaba sha256 en hex (64), largo %d", len(a))
	}
}

func TestRecommendationLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	r, _ := NewRecommendation(validInput(), now)

	approved, err := r.Approve("franco", now.Add(time.Hour))
	if err != nil {
		t.Fatalf("aprobar: %v", err)
	}
	if r.Status != StatusProposed {
		t.Error("Approve no debe modificar el original")
	}
	if approved.Status != StatusApproved || approved.ApprovedBy != "franco" || approved.ApprovedAt == nil {
		t.Errorf("aprobación mal registrada: %+v", approved)
	}

	executed, err := approved.MarkExecuted()
	if err != nil || executed.Status != StatusExecuted {
		t.Fatalf("ejecutar: %v %q", err, executed.Status)
	}
	measured, err := executed.MarkMeasured()
	if err != nil || measured.Status != StatusMeasured {
		t.Fatalf("medir: %v %q", err, measured.Status)
	}
}

func TestRecommendationRejectsInvalidTransitions(t *testing.T) {
	now := time.Now()
	proposed, _ := NewRecommendation(validInput(), now)
	approved, _ := proposed.Approve("franco", now)
	rejected, _ := proposed.Reject("no convence")

	tests := []struct {
		name string
		do   func() error
	}{
		{"aprobar sin autor", func() error { _, err := proposed.Approve(" ", now); return err }},
		{"aprobar dos veces", func() error { _, err := approved.Approve("franco", now); return err }},
		{"aprobar una rechazada", func() error { _, err := rejected.Approve("franco", now); return err }},
		{"rechazar sin motivo", func() error { _, err := proposed.Reject(""); return err }},
		{"rechazar una aprobada", func() error { _, err := approved.Reject("tarde"); return err }},
		{"ejecutar sin aprobar", func() error { _, err := proposed.MarkExecuted(); return err }},
		{"medir sin ejecutar", func() error { _, err := approved.MarkMeasured(); return err }},
		{"fallar sin aprobar", func() error { _, err := proposed.MarkFailed(); return err }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.do(); !errors.Is(err, ErrInvalidTransition) {
				t.Fatalf("error = %v, quería ErrInvalidTransition", err)
			}
		})
	}
}

func TestMarkFailedFromApproved(t *testing.T) {
	r, _ := NewRecommendation(validInput(), time.Now())
	approved, _ := r.Approve("franco", time.Now())

	failed, err := approved.MarkFailed()

	if err != nil || failed.Status != StatusFailed {
		t.Fatalf("fallar: %v %q", err, failed.Status)
	}
}

func TestBaselineIsCopied(t *testing.T) {
	in := validInput()
	r, _ := NewRecommendation(in, time.Now())

	in.Baseline["ctr"] = 99

	if r.Baseline["ctr"] != 1.2 {
		t.Error("la recomendación no debe compartir el mapa de la entrada")
	}
}

func TestNewRecommendation_AccountOnlyForNewAudienceOrCampaign(t *testing.T) {
	cases := []struct {
		name    string
		target  TargetType
		typ     Type
		v       Variable
		main    string
		wantErr bool
	}{
		{"público nuevo en la cuenta", TargetAccount, TypeNewAudience, VariableAudience, "purchasers:180d", false},
		{"público nuevo en una campaña", TargetCampaign, TypeNewAudience, VariableAudience, "purchasers:180d", true},
		{"pausar la cuenta", TargetAccount, TypePause, VariableStatus, "", true},
		{"público nuevo con otra variable", TargetAccount, TypeNewAudience, VariableCopy, "purchasers:180d", true},
		{"campaña nueva en la cuenta", TargetAccount, TypeNewCampaign, VariableBudget, "5000|Ventas", false},
		{"campaña nueva sobre una campaña", TargetCampaign, TypeNewCampaign, VariableBudget, "5000|Ventas", true},
		{"campaña nueva con otra variable", TargetAccount, TypeNewCampaign, VariableAudience, "5000|Ventas", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := validInput()
			in.TargetType, in.TargetID, in.Type, in.Variable, in.MainValue = tc.target, "act_331498724", tc.typ, tc.v, tc.main
			_, err := NewRecommendation(in, time.Now())
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if err != nil && !errors.Is(err, ErrInvalidRecommendation) {
				t.Errorf("err = %v", err)
			}
		})
	}
}
