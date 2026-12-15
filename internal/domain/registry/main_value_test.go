package registry

import (
	"errors"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func TestCanonicalMainValue(t *testing.T) {
	tests := []struct {
		typ     Type
		in, out string
		wantErr bool
	}{
		{TypeBudgetUp, " 12000 ", "12000.00", false},
		{TypeBudgetDown, "8000.5", "8000.50", false},
		{TypeBudgetUp, "12.000", "", true}, // separador de miles: ambiguo
		{TypeBudgetUp, "12,000", "", true},
		{TypeBudgetUp, "$12000", "", true},
		{TypeBudgetUp, "0", "", true},
		{TypeBudgetUp, "99999999999999999999", "", true},
		{TypeBudgetUp, "", "", true},
		{TypePause, "lo que sea", "", false},
		{TypeActivate, "", "", false},
		{TypeCopyChange, ` {"headline":" Más Hats ","primary_text":"Nuevo texto "} `, `{"primary_text":"Nuevo texto","headline":"Más Hats"}`, false},
		{TypeCopyChange, "Nuevo texto suelto", "", true},
		{TypeNewAudience, " ADD_TO_CART:30d ", "add_to_cart:30d", false},
		{TypeNewAudience, "lookalike:52524540392467:ar:1%", "lookalike:52524540392467:AR:1%", false},
		{TypeNewAudience, "carrito 30 días", "", true},
		{TypeAudienceChange, " AGE:25-45 ", "age:25-45", false},
		{TypeAudienceChange, "countries:uy,ar", "countries:AR,UY", false},
		{TypeAudienceChange, "mujeres de 25 a 45", "", true},
		{TypeNewAudience, "visitors:365d", "", true},
		{TypeDuplicate, " 6994844031663 ", "6994844031663", false},
		{TypeDuplicate, "el conjunto ganador", "", true},
		{TypeDuplicate, "", "", true},
		{TypeNewCampaign, " 5000 | Ventas gorras ", "5000.00|Ventas gorras", false},
		{TypeNewCampaign, "5000|Ventas|gender:female;AGE:25-45", "5000.00|Ventas|age:25-45;gender:female", false},
		{TypeNewCampaign, "5000", "", true},
		{TypeNewCampaign, "Campaña gorras", "", true},
		{TypeNewCampaign, "0|Ventas", "", true},
		{TypeNewCampaign, "5000|Ventas|mujeres", "", true},
	}
	for _, tt := range tests {
		got, err := CanonicalMainValue(tt.typ, tt.in)
		if (err != nil) != tt.wantErr || got != tt.out {
			t.Errorf("%s %q → %q, %v", tt.typ, tt.in, got, err)
		}
		if err != nil && !errors.Is(err, ErrInvalidRecommendation) {
			t.Errorf("%s %q: error %v", tt.typ, tt.in, err)
		}
	}
	if BudgetMainValue(domain.MoneyFromPesos(12000)) != "12000.00" {
		t.Error("BudgetMainValue")
	}
}
