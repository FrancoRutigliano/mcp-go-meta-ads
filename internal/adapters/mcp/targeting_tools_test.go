package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

const testAccountID = "act_331498724"

func targetingReader(t *testing.T) *fakeReader {
	t.Helper()
	var raw map[string]any
	err := json.Unmarshal([]byte(`{"age_min":18,"age_max":65,"genders":[2],
	 "geo_locations":{"countries":["AR"],"location_types":["home"]},
	 "custom_audiences":[{"id":"6954459176263","name":"WEB 180"}],
	 "flexible_spec":[{"interests":[{"id":"6003352962957","name":"Sombrero"}]}],
	 "publisher_platforms":["instagram"]}`), &raw)
	if err != nil {
		t.Fatal(err)
	}
	return &fakeReader{
		targeting: domain.AdSetTargeting{ID: "6960821350463", Name: "3.1 Todos", Status: domain.CampaignPaused,
			CampaignID: "6960821350263", Targeting: domain.NewTargeting(raw)},
		options: []domain.TargetingOption{{ID: "6003352962957", Name: "Sombrero", Detail: "Compras > Sombrero", SizeLow: 1000000, SizeHigh: 1200000}},
		audience: domain.AudienceInfo{ID: "6960823359863", Name: "Purchase 30 - 2026", Kind: domain.AudienceListCustom,
			AccountID: "331498724", Ready: true},
	}
}

func TestGetAdSetTargeting_ShowsEachDimension(t *testing.T) {
	res, _ := getAdSetTargetingHandler(app.NewGetAdSetTargeting(targetingReader(t)))(context.Background(),
		newRequest(map[string]any{"adset_id": "6960821350463"}))
	var got adSetTargetingDTO
	dataOf(t, res, &got)
	if got.Name != "3.1 Todos" || got.AdvantageAudience {
		t.Errorf("conjunto inesperado: %+v", got)
	}
	want := map[string]string{"age": "age:18-65", "gender": "gender:female", "countries": "countries:AR"}
	for dim, cur := range want {
		if got.Dimensions[dim].Current != cur {
			t.Errorf("%s = %q, se esperaba %q", dim, got.Dimensions[dim].Current, cur)
		}
	}
	if it := got.Dimensions["interests"].Items; len(it) != 1 || it[0] != (targetRefDTO{ID: "6003352962957", Name: "Sombrero"}) {
		t.Errorf("intereses inesperados: %+v", it)
	}
	if it := got.Dimensions["include_audiences"].Items; len(it) != 1 || it[0] != (targetRefDTO{ID: "6954459176263", Name: "WEB 180"}) {
		t.Errorf("públicos incluidos inesperados: %+v", it)
	}
	if len(got.Dimensions["exclude_audiences"].Items) != 0 {
		t.Errorf("no debería excluir públicos: %+v", got.Dimensions["exclude_audiences"])
	}
}

func TestSearchTargeting_ListsIDs(t *testing.T) {
	res, _ := searchTargetingHandler(app.NewSearchTargeting(targetingReader(t)))(context.Background(),
		newRequest(map[string]any{"kind": "interest", "query": "sombrero"}))
	var got struct {
		Options []targetingOptionDTO `json:"options"`
	}
	dataOf(t, res, &got)
	if len(got.Options) != 1 {
		t.Fatalf("se esperaba una opción: %+v", got)
	}
	o := got.Options[0]
	if o.ID != "6003352962957" || o.Name != "Sombrero" || o.Detail != "Compras > Sombrero" || o.Size["low"] != 1000000 || o.Size["high"] != 1200000 {
		t.Errorf("opción inesperada: %+v", o)
	}
}

func TestProposeAudienceChange_ThenConfirm(t *testing.T) {
	fake, store, writer := targetingReader(t), memstore.New(), &noopWriter{}
	propose := proposeAudienceChangeHandler(app.NewProposeTargeting(fake, store, testAccountID))

	res, _ := propose(context.Background(), newRequest(map[string]any{"adset_id": "6960821350463", "change": "exclude_audiences:6960823359863"}))
	out := resultText(res)
	if res.IsError || writer.calls != 0 {
		t.Fatalf("propose tiene que responder sin escribir: %q", out)
	}
	for _, want := range []string{"3.1 Todos", "Públicos excluidos", "Purchase 30 - 2026", "No suma gasto",
		"target_type=adset", "target_id=6960821350463", "type=audience_change", "variable_changed=audience",
		"main_value=exclude_audiences:6960823359863", "confirm_action"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en: %q", want, out)
		}
	}

	confirm := confirmActionHandler(app.NewConfirmProposal(store, fake, writer, passGate{}, nil))
	res2, _ := confirm(context.Background(), newRequest(map[string]any{"proposal_id": proposalIDFrom(t, out), "recommendation_id": 1}))
	got := resultText(res2)
	if res2.IsError || writer.calls != 1 || writer.targeting.Current(domain.DimExcludeAudiences) != "exclude_audiences:6960823359863" {
		t.Fatalf("confirm no aplicó: %q", got)
	}
	if !strings.Contains(got, "Hecho") || !strings.Contains(got, "3.1 Todos") {
		t.Errorf("confirmación inesperada: %q", got)
	}
}

func TestProposeAudienceChange_AdvantageWarning(t *testing.T) {
	fake := targetingReader(t)
	raw := fake.targeting.Targeting.Raw()
	raw["targeting_automation"] = map[string]any{"advantage_audience": float64(1)}
	fake.targeting.Targeting = domain.NewTargeting(raw)
	res, _ := proposeAudienceChangeHandler(app.NewProposeTargeting(fake, memstore.New(), testAccountID))(context.Background(),
		newRequest(map[string]any{"adset_id": "6960821350463", "change": "gender:all"}))
	if out := resultText(res); !strings.Contains(out, "sugerencia") {
		t.Errorf("falta el aviso de Advantage+: %q", out)
	}
}

func TestProposeAudienceChange_ExplainsRejections(t *testing.T) {
	cases := []struct{ change, want string }{
		{"age:10-20", "la edad va de 18 a 65"},
		{"gender:female", "ya es esa"},
		{"budget:1", "dimensión desconocida"},
	}
	for _, tc := range cases {
		t.Run(tc.change, func(t *testing.T) {
			res, _ := proposeAudienceChangeHandler(app.NewProposeTargeting(targetingReader(t), memstore.New(), testAccountID))(
				context.Background(), newRequest(map[string]any{"adset_id": "6960821350463", "change": tc.change}))
			if !res.IsError || !strings.Contains(resultText(res), tc.want) {
				t.Errorf("respuesta = %q", resultText(res))
			}
		})
	}
}

func TestTargetingTools_AreReadOnly(t *testing.T) {
	for _, tool := range []struct {
		name string
		ro   *bool
	}{
		{getAdSetTargetingTool().Name, getAdSetTargetingTool().Annotations.ReadOnlyHint},
		{searchTargetingTool().Name, searchTargetingTool().Annotations.ReadOnlyHint},
		{proposeAudienceChangeTool().Name, proposeAudienceChangeTool().Annotations.ReadOnlyHint},
	} {
		if tool.ro == nil || !*tool.ro {
			t.Errorf("%s tiene que ser sin efecto", tool.name)
		}
	}
}

func TestTargetingTools_WarnAboutRadiusLocations(t *testing.T) {
	fake := targetingReader(t)
	raw := fake.targeting.Targeting.Raw()
	raw["geo_locations"] = map[string]any{"custom_locations": []any{map[string]any{"name": "San Gabriel", "radius": float64(20), "distance_unit": "kilometer"}}}
	fake.targeting.Targeting = domain.NewTargeting(raw)

	res, _ := getAdSetTargetingHandler(app.NewGetAdSetTargeting(fake))(context.Background(), newRequest(map[string]any{"adset_id": "6960821350463"}))
	if out := resultText(res); !strings.Contains(out, "San Gabriel a 20 km") {
		t.Errorf("get_adset_targeting no muestra el radio: %q", out)
	}
	res, _ = proposeAudienceChangeHandler(app.NewProposeTargeting(fake, memstore.New(), testAccountID))(context.Background(),
		newRequest(map[string]any{"adset_id": "6960821350463", "change": "countries:AR"}))
	out := resultText(res)
	if !strings.Contains(out, "También se reemplaza esta ubicación actual: San Gabriel a 20 km") {
		t.Errorf("la propuesta no avisa: %q", out)
	}
	p := domain.Proposal{EntityName: "3.1 Todos", Field: "countries", Before: "countries:", After: "countries:AR",
		Targeting: &domain.TargetingDraft{ReplacedLocations: []string{"San Gabriel a 20 km"}}}
	if got := formatTargetingConfirmation(p); !strings.Contains(got, "Se reemplazó también: San Gabriel a 20 km") {
		t.Errorf("confirmación = %q", got)
	}
}
