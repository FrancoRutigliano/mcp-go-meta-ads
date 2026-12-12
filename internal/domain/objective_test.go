package domain

import "testing"

func TestObjectiveKindOf(t *testing.T) {
	cases := map[string]ObjectiveKind{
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
		"":                      ObjectiveUnknown,
		"ALGO_NUEVO":            ObjectiveUnknown,
	}
	for raw, want := range cases {
		if got := ObjectiveKindOf(raw); got != want {
			t.Errorf("ObjectiveKindOf(%q) = %q, want %q", raw, got, want)
		}
	}
}

// Una campaña de objetivo desconocido se evalúa como venta: es el criterio que
// ya se usaba y no inventa una regla nueva para algo que no conocemos.
func TestObjectiveKind_SeeksSales(t *testing.T) {
	for _, k := range []ObjectiveKind{ObjectiveSales, ObjectiveUnknown} {
		if !k.SeeksSales() {
			t.Errorf("%q debería evaluarse por ventas", k)
		}
	}
	for _, k := range []ObjectiveKind{ObjectiveTraffic, ObjectiveEngagement, ObjectiveAwareness, ObjectiveLeads, ObjectiveAppPromotion} {
		if k.SeeksSales() {
			t.Errorf("%q no debería evaluarse por ventas", k)
		}
	}
}
