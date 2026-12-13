package domain

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseTargetingChange_Canonical(t *testing.T) {
	cases := []struct{ in, want string }{
		{"age:25-45", "age:25-45"},
		{" AGE:18-65 ", "age:18-65"},
		{"gender:Female", "gender:female"},
		{"gender:all", "gender:all"},
		{"countries:uy,AR", "countries:AR,UY"},
		{"regions:3844,3843", "regions:3843,3844"},
		{"cities:2398834@25,100@17km", "cities:100@17km,2398834@25km"},
		{"interests:6004160395895,6003352962957", "interests:6003352962957,6004160395895"},
		{"interests:", "interests:"},
		{"include_audiences:6954459176263", "include_audiences:6954459176263"},
		{"exclude_audiences:", "exclude_audiences:"},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			c, err := ParseTargetingChange(tc.in)
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got := c.Canonical(); got != tc.want {
				t.Errorf("Canonical() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseTargetingChange_Rejects(t *testing.T) {
	for _, in := range []string{
		"", "age", "age:17-45", "age:25-66", "age:45-25", "age:abc", "gender:otro",
		"countries:", "countries:ARG", "regions:", "regions:x", "cities:1@5", "cities:1@100", "cities:1",
		"interests:abc", "include_audiences:1/2", "budget:100", "countries:AR,AR",
	} {
		t.Run(in, func(t *testing.T) {
			if _, err := ParseTargetingChange(in); !errors.Is(err, ErrInvalidTargeting) {
				t.Errorf("err = %v, want ErrInvalidTargeting", err)
			}
		})
	}
}

// Segmentación como la del conjunto "3.1 Todos 180 + BBDD" de la cuenta.
const manualTargeting = `{"age_max":65,"age_min":18,"genders":[2],
 "custom_audiences":[{"id":"6954459176263","name":"WEB 180"},{"id":"6954459267463","name":"VIO CONTENIDO 180"}],
 "excluded_custom_audiences":[{"id":"6960823359863","name":"Purchase 30 - 2026"}],
 "geo_locations":{"countries":["AR"],"location_types":["frequently_in","home","recent"]},
 "brand_safety_content_filter_levels":["FACEBOOK_RELAXED","AN_RELAXED"],
 "flexible_spec":[{"interests":[{"id":"6003352962957","name":"Sombrero"}]},{"behaviors":[{"id":"1","name":"b"}]}],
 "publisher_platforms":["instagram"]}`

// Con Advantage+ audiencia: edad y sexo son sugerencias (age_range).
const advantageTargeting = `{"age_max":65,"age_min":20,"age_range":[25,65],"genders":[2],
 "geo_locations":{"custom_locations":[{"latitude":-34.38,"longitude":-58.69,"radius":20,"distance_unit":"kilometer"}],
 "location_types":["home"]},"targeting_automation":{"advantage_audience":1,"individual_setting":{"age":1,"gender":1}}}`

func targetingFrom(t *testing.T, s string) Targeting {
	t.Helper()
	var raw map[string]any
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		t.Fatal(err)
	}
	return NewTargeting(raw)
}

func TestTargeting_Current(t *testing.T) {
	manual, adv := targetingFrom(t, manualTargeting), targetingFrom(t, advantageTargeting)
	cases := []struct {
		tg   Targeting
		dim  TargetingDimension
		want string
	}{
		{manual, DimAge, "age:18-65"},
		{adv, DimAge, "age:25-65"},
		{manual, DimGender, "gender:female"},
		{manual, DimCountries, "countries:AR"},
		{adv, DimCountries, "countries:"},
		{manual, DimInterests, "interests:6003352962957"},
		{manual, DimIncludeAudiences, "include_audiences:6954459176263,6954459267463"},
		{manual, DimExcludeAudiences, "exclude_audiences:6960823359863"},
		{adv, DimIncludeAudiences, "include_audiences:"},
	}
	for _, tc := range cases {
		if got := tc.tg.Current(tc.dim); got != tc.want {
			t.Errorf("Current(%s) = %q, want %q", tc.dim, got, tc.want)
		}
	}
	if manual.AdvantageAudience() || !adv.AdvantageAudience() {
		t.Error("AdvantageAudience mal leído")
	}
}

func TestTargeting_ApplyChangesOnlyThatDimension(t *testing.T) {
	cases := []string{
		"age:25-45", "gender:all", "gender:male", "countries:AR,UY", "regions:3843", "cities:2398834@25km",
		"interests:6004160395895", "interests:", "include_audiences:6954459176263", "exclude_audiences:",
	}
	for _, in := range cases {
		t.Run(in, func(t *testing.T) {
			before := targetingFrom(t, manualTargeting)
			snapshot := before.Raw()
			c, _ := ParseTargetingChange(in)

			after, err := before.Apply(c)
			if err != nil {
				t.Fatal(err)
			}
			if got := after.Current(c.Dimension); got != c.Canonical() {
				t.Errorf("después de aplicar, Current = %q, want %q", got, c.Canonical())
			}
			if !reflect.DeepEqual(before.Raw(), snapshot) {
				t.Error("Apply no puede modificar la segmentación original")
			}
			for _, other := range TargetingDimensions() {
				if other != c.Dimension && !c.touchesLocation(other) && after.Current(other) != before.Current(other) {
					t.Errorf("cambió %s sin pedirlo: %q → %q", other, before.Current(other), after.Current(other))
				}
			}
			raw := after.Raw()
			for _, keep := range []string{"brand_safety_content_filter_levels", "publisher_platforms"} {
				if _, ok := raw[keep]; !ok {
					t.Errorf("se perdió %s", keep)
				}
			}
		})
	}
}

func TestTargeting_ApplyKeepsLocationTypesAndBehaviors(t *testing.T) {
	c, _ := ParseTargetingChange("regions:3843")
	after, _ := targetingFrom(t, manualTargeting).Apply(c)
	geo := after.Raw()["geo_locations"].(map[string]any)
	if _, ok := geo["countries"]; ok {
		t.Error("cambiar a regiones reemplaza los países")
	}
	if !reflect.DeepEqual(geo["location_types"], []any{"frequently_in", "home", "recent"}) {
		t.Errorf("location_types = %v", geo["location_types"])
	}

	c, _ = ParseTargetingChange("interests:")
	after, _ = targetingFrom(t, manualTargeting).Apply(c)
	spec, _ := after.Raw()["flexible_spec"].([]any)
	if len(spec) != 1 || spec[0].(map[string]any)["behaviors"] == nil || spec[0].(map[string]any)["interests"] != nil {
		t.Errorf("flexible_spec = %v", spec)
	}
}

func TestTargeting_AdvantageAgeAndGenderAreSuggestions(t *testing.T) {
	adv := targetingFrom(t, advantageTargeting)
	c, _ := ParseTargetingChange("age:30-50")
	after, err := adv.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	raw := after.Raw()
	if !reflect.DeepEqual(raw["age_range"], []any{float64(30), float64(50)}) || raw["age_min"] != float64(20) || raw["age_max"] != float64(65) {
		t.Errorf("con Advantage+ se cambia la sugerencia (age_range), no los límites: %v", raw)
	}
	if !c.IsSuggestionUnder(adv) {
		t.Error("la edad con Advantage+ es una sugerencia")
	}
	countries, _ := ParseTargetingChange("countries:AR")
	if countries.IsSuggestionUnder(adv) {
		t.Error("la ubicación nunca es sugerencia")
	}
}

func TestTargeting_ItemsKeepMetasNames(t *testing.T) {
	tg := targetingFrom(t, manualTargeting)
	if got := tg.Items(DimIncludeAudiences); len(got) != 2 || got[0] != (TargetingItem{ID: "6954459176263", Name: "WEB 180"}) {
		t.Errorf("públicos = %+v", got)
	}
	if got := tg.Items(DimInterests); len(got) != 1 || got[0].Name != "Sombrero" {
		t.Errorf("intereses = %+v", got)
	}
	if got := tg.Items(DimCountries); len(got) != 1 || got[0].ID != "AR" {
		t.Errorf("países = %+v", got)
	}
	if got := tg.Items(DimRegions); len(got) != 0 {
		t.Errorf("regiones = %+v", got)
	}
}

func TestTargetingError_ExplainsTheReason(t *testing.T) {
	_, err := ParseTargetingChange("age:10-20")
	var te *TargetingError
	if !errors.As(err, &te) || te.Reason == "" || !errors.Is(err, ErrInvalidTargeting) {
		t.Errorf("err = %v", err)
	}
}

func TestTargeting_OtherLocationsAreVisibleAndReplaced(t *testing.T) {
	adv := targetingFrom(t, advantageTargeting)
	if got := adv.OtherLocations(); len(got) != 1 || got[0] != "-34.3800,-58.6900 a 20 km" {
		t.Errorf("OtherLocations = %v", got)
	}
	c, _ := ParseTargetingChange("countries:AR")
	after, _ := adv.Apply(c)
	if len(after.OtherLocations()) != 0 || after.LocationFingerprint() == adv.LocationFingerprint() {
		t.Errorf("cambiar la ubicación reemplaza el radio: %v", after.Raw()["geo_locations"])
	}
	if targetingFrom(t, manualTargeting).OtherLocations() != nil {
		t.Error("sin ubicaciones raras no hay nada que avisar")
	}
}

func TestIsSuggestionUnder_Advantage(t *testing.T) {
	adv := targetingFrom(t, advantageTargeting)
	for in, want := range map[string]bool{
		"age:30-50": true, "gender:all": true, "interests:1": true, "include_audiences:1": true,
		"exclude_audiences:1": false, "countries:AR": false,
	} {
		c, _ := ParseTargetingChange(in)
		if got := c.IsSuggestionUnder(adv); got != want {
			t.Errorf("%s: %v, want %v", in, got, want)
		}
	}
}

func TestApplyInterests_KeepsAndOrLogic(t *testing.T) {
	c, _ := ParseTargetingChange("interests:6004160395895")
	after, err := targetingFrom(t, manualTargeting).Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	spec := after.Raw()["flexible_spec"].([]any)
	if len(spec) != 2 || spec[0].(map[string]any)["behaviors"] == nil || spec[1].(map[string]any)["interests"] == nil {
		t.Errorf("los intereses nuevos van en su propio grupo: %v", spec)
	}
	for name, spec := range map[string]string{
		"mezclados con comportamientos": `[{"interests":[{"id":"1"}],"behaviors":[{"id":"2"}]}]`,
		"en dos grupos (y)":             `[{"interests":[{"id":"1"}]},{"interests":[{"id":"2"}]}]`,
	} {
		raw := `{"geo_locations":{"countries":["AR"]},"flexible_spec":` + spec + `}`
		if _, err := targetingFrom(t, raw).Apply(c); !errors.Is(err, ErrInvalidTargeting) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestLocationsReplacedBy_ListsEverythingThatGoes(t *testing.T) {
	raw := `{"geo_locations":{"countries":["AR"],"regions":[{"key":"97","name":"Buenos Aires"}],"zips":[{"key":"AR:1629"}],
	 "custom_locations":[{"name":"Pilar","radius":10,"distance_unit":"mile"}]},"excluded_geo_locations":{"regions":[{"key":"101"}]}}`
	tg := targetingFrom(t, raw)
	c, _ := ParseTargetingChange("countries:AR,UY")
	got := tg.LocationsReplacedBy(c)
	want := []string{"regions:97", "Pilar a 10 millas", "zips (1)"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("LocationsReplacedBy = %v, want %v", got, want)
	}
	after, _ := tg.Apply(c)
	if after.Raw()["excluded_geo_locations"] == nil {
		t.Error("las exclusiones de ubicación no se tocan")
	}
	age, _ := ParseTargetingChange("age:25-45")
	if tg.LocationsReplacedBy(age) != nil {
		t.Error("un cambio que no es de ubicación no reemplaza nada")
	}
}

func TestCities_CanonicalMatchesCurrentWhateverTheKeyLength(t *testing.T) {
	raw := `{"geo_locations":{"cities":[{"key":"123","radius":20,"distance_unit":"kilometer"},{"key":"12","radius":20,"distance_unit":"kilometer"}]}}`
	c, _ := ParseTargetingChange("cities:12@20,123@20")
	if got := targetingFrom(t, raw).Current(DimCities); got != c.Canonical() {
		t.Errorf("Current = %q, Canonical = %q", got, c.Canonical())
	}
}

func TestValidate_DuplicatesUnsorted(t *testing.T) {
	c := TargetingChange{Dimension: DimInterests, Values: []string{"2", "1", "2"}}
	if err := c.Validate(); !errors.Is(err, ErrInvalidTargeting) {
		t.Errorf("err = %v", err)
	}
}

func TestApply_RefusesIncompleteTargeting(t *testing.T) {
	c, _ := ParseTargetingChange("age:25-45")
	if _, err := NewTargeting(nil).Apply(c); !errors.Is(err, ErrInvalidTargeting) {
		t.Errorf("sin ubicación no se reescribe: err = %v", err)
	}
}

func TestApply_RejectsIncludedAndExcluded(t *testing.T) {
	c, _ := ParseTargetingChange("include_audiences:6960823359863")
	if _, err := targetingFrom(t, manualTargeting).Apply(c); !errors.Is(err, ErrInvalidTargeting) {
		t.Errorf("err = %v", err)
	}
}

func TestApply_AdvantageAgeWithinLimits(t *testing.T) {
	c, _ := ParseTargetingChange("age:18-40") // el límite del conjunto arranca en 20
	if _, err := targetingFrom(t, advantageTargeting).Apply(c); !errors.Is(err, ErrInvalidTargeting) {
		t.Errorf("err = %v", err)
	}
}

func TestTargeting_KeepsLargeNumbersExact(t *testing.T) {
	dec := json.NewDecoder(strings.NewReader(`{"geo_locations":{"countries":["AR"]},"x_unknown":{"id":120330000012345678}}`))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		t.Fatal(err)
	}
	c, _ := ParseTargetingChange("gender:male")
	after, _ := NewTargeting(raw).Apply(c)
	b, _ := json.Marshal(after.Raw())
	if !strings.Contains(string(b), `"id":120330000012345678`) {
		t.Errorf("se corrompió el número: %s", b)
	}
}

func TestUsableIn_NeedsAnAccount(t *testing.T) {
	a := AudienceInfo{Kind: AudienceListCustom, Ready: true}
	if a.UsableIn("") {
		t.Error("sin cuenta no se usa")
	}
}
