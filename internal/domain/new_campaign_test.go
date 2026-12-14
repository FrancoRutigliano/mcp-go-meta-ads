package domain

import (
	"errors"
	"strings"
	"testing"
)

func mustChanges(t *testing.T, specs ...string) []TargetingChange {
	t.Helper()
	out := make([]TargetingChange, 0, len(specs))
	for _, s := range specs {
		c, err := ParseTargetingChange(s)
		if err != nil {
			t.Fatalf("ParseTargetingChange(%q): %v", s, err)
		}
		out = append(out, c)
	}
	return out
}

func TestNewCampaignRequest_BuildTargeting_StartsFromArgentina(t *testing.T) {
	r := NewCampaignRequest{Name: "Ventas gorras", DailyBudget: MoneyFromPesos(5000)}

	got, err := r.BuildTargeting()

	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if c := got.Current(DimCountries); c != "countries:AR" {
		t.Errorf("países = %q, want AR", c)
	}
	if a := got.Current(DimAge); a != "age:18-65" {
		t.Errorf("edad = %q, want 18-65", a)
	}
	if got.AdvantageAudience() {
		t.Error("la base no usa Advantage+ audiencia: la segmentación pedida es un límite")
	}
}

func TestNewCampaignRequest_BuildTargeting_AppliesEachPart(t *testing.T) {
	r := NewCampaignRequest{Name: "Ventas", DailyBudget: MoneyFromPesos(5000),
		Targeting: mustChanges(t, "age:25-45", "gender:female", "regions:3843", "include_audiences:120000000000001")}

	got, err := r.BuildTargeting()

	if err != nil {
		t.Fatalf("err = %v", err)
	}
	for dim, want := range map[TargetingDimension]string{
		DimAge: "age:25-45", DimGender: "gender:female", DimRegions: "regions:3843", DimCountries: "countries:",
		DimIncludeAudiences: "include_audiences:120000000000001",
	} {
		if c := got.Current(dim); c != want {
			t.Errorf("%s = %q, want %q", dim, c, want)
		}
	}
}

func TestNewCampaignRequest_Validate(t *testing.T) {
	cases := []struct {
		name string
		req  NewCampaignRequest
		want string
	}{
		{"sin nombre", NewCampaignRequest{Name: "  ", DailyBudget: MoneyFromPesos(5000)}, "nombre"},
		{"nombre largo", NewCampaignRequest{Name: strings.Repeat("a", 101), DailyBudget: MoneyFromPesos(5000)}, "nombre"},
		{"sin presupuesto", NewCampaignRequest{Name: "x"}, "presupuesto"},
		{"nombre con barra", NewCampaignRequest{Name: "a|b", DailyBudget: MoneyFromPesos(5000)}, "|"},
		{"dimensión repetida", NewCampaignRequest{Name: "x", DailyBudget: MoneyFromPesos(5000),
			Targeting: mustChanges(t, "age:25-45", "age:30-40")}, "una vez"},
		{"dos ubicaciones", NewCampaignRequest{Name: "x", DailyBudget: MoneyFromPesos(5000),
			Targeting: mustChanges(t, "countries:AR", "regions:3843")}, "ubicación"},
		{"incluido y excluido", NewCampaignRequest{Name: "x", DailyBudget: MoneyFromPesos(5000),
			Targeting: mustChanges(t, "include_audiences:120000000000001", "exclude_audiences:120000000000001")}, "incluido y excluido"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.req.BuildTargeting()
			if !errors.Is(err, ErrInvalidNewCampaign) && !errors.Is(err, ErrInvalidTargeting) {
				t.Fatalf("err = %v, want ErrInvalidNewCampaign o ErrInvalidTargeting", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %q, want que mencione %q", err, tc.want)
			}
		})
	}
}

func TestCampaignPartialError_UnwrapsBoth(t *testing.T) {
	cause := errors.New("meta dijo no")
	err := error(&CampaignPartialError{CampaignID: "120000000000001", Cause: cause})

	if !errors.Is(err, ErrCampaignPartial) || !errors.Is(err, cause) {
		t.Errorf("errors.Is no llega a ErrCampaignPartial y a la causa: %v", err)
	}
}

func TestNewCampaignRequest_MainValueIsCanonical(t *testing.T) {
	r := NewCampaignRequest{Name: " Ventas ", DailyBudget: MoneyFromPesos(5000), Targeting: mustChanges(t, "gender:female", "age:25-45")}

	if got := r.MainValue(); got != "5000.00|Ventas|age:25-45;gender:female" {
		t.Errorf("MainValue() = %q", got)
	}
	if got := (NewCampaignRequest{Name: "Ventas", DailyBudget: MoneyFromPesos(5000)}).MainValue(); got != "5000.00|Ventas" {
		t.Errorf("sin segmentación: %q", got)
	}
}
