package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

func adSetTargeting(t *testing.T, status domain.CampaignStatus, raw string) domain.AdSetTargeting {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	return domain.AdSetTargeting{ID: "201", Name: "3.1 Todos", Status: status, CampaignID: "101", Targeting: domain.NewTargeting(m)}
}

const womenAR = `{"age_min":18,"age_max":65,"genders":[2],"geo_locations":{"countries":["AR"],"location_types":["home"]},"publisher_platforms":["instagram"]}`

const womenARAdvantage = `{"age_min":18,"age_max":65,"age_range":[25,65],"genders":[2],"geo_locations":{"countries":["AR"]},
 "targeting_automation":{"advantage_audience":1}}`

func mustChange(t *testing.T, v string) domain.TargetingChange {
	t.Helper()
	c, err := domain.ParseTargetingChange(v)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestProposeTargeting_BuildsWithoutWriting(t *testing.T) {
	reader := &fakeReader{targeting: adSetTargeting(t, domain.CampaignActive, womenAR), campaign: cboCampaign(domain.CampaignActive)}
	store := memstore.New()

	p, err := NewProposeTargeting(reader, store, testAccount).Execute(context.Background(), "201", mustChange(t, "age:25-45"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != domain.ProposalTargeting || p.TargetID() != "201" || p.Level != domain.LevelAdSet || p.CampaignName != "Ventas" ||
		p.Before != "age:18-65" || p.After != "age:25-45" || !p.Active || p.Targeting == nil || p.Targeting.Suggestion {
		t.Fatalf("propuesta mal armada: %+v", p)
	}
	if _, ok := store.Get(p.ID); !ok {
		t.Error("la propuesta tiene que quedar guardada")
	}
}

func TestProposeTargeting_AdvantageAgeIsASuggestion(t *testing.T) {
	reader := &fakeReader{targeting: adSetTargeting(t, domain.CampaignPaused, womenARAdvantage)}
	p, err := NewProposeTargeting(reader, memstore.New(), testAccount).Execute(context.Background(), "201", mustChange(t, "age:30-50"))
	if err != nil || !p.Targeting.Suggestion || p.Before != "age:25-65" {
		t.Fatalf("p = %+v, err = %v", p, err)
	}
}

func TestProposeTargeting_ChecksAudiences(t *testing.T) {
	mine := domain.AudienceInfo{ID: "6954459176263", Name: "WEB 180", Kind: domain.AudienceListCustom, AccountID: "331498724", Ready: true}
	notReady := mine
	notReady.ID, notReady.Ready = "6954914974063", false
	reader := &fakeReader{targeting: adSetTargeting(t, domain.CampaignPaused, womenAR),
		audienceByID: map[string]domain.AudienceInfo{mine.ID: mine, notReady.ID: notReady}}
	uc := NewProposeTargeting(reader, memstore.New(), testAccount)

	p, err := uc.Execute(context.Background(), "201", mustChange(t, "include_audiences:6954459176263"))
	if err != nil || p.Targeting.AudienceNames["6954459176263"] != "WEB 180" {
		t.Fatalf("p = %+v, err = %v", p, err)
	}
	_, err = uc.Execute(context.Background(), "201", mustChange(t, "exclude_audiences:6954459176263,6954914974063"))
	if !errors.Is(err, domain.ErrBadTargetingAudience) || domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("err = %v", err)
	}
}

func TestProposeTargeting_Rejects(t *testing.T) {
	cases := []struct {
		name   string
		status domain.CampaignStatus
		change string
		want   error
	}{
		{"ya es así", domain.CampaignActive, "gender:female", domain.ErrTargetingUnchanged},
		{"archivado", domain.CampaignArchived, "gender:all", domain.ErrNotEditable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := &fakeReader{targeting: adSetTargeting(t, tc.status, womenAR)}
			_, err := NewProposeTargeting(reader, memstore.New(), testAccount).Execute(context.Background(), "201", mustChange(t, tc.change))
			if !errors.Is(err, tc.want) || domain.KindOf(err) != domain.KindInvalidInput {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
	_, err := NewProposeTargeting(&fakeReader{}, memstore.New(), testAccount).Execute(context.Background(), "201", domain.TargetingChange{Dimension: "budget"})
	if !errors.Is(err, domain.ErrInvalidTargeting) {
		t.Errorf("cambio inválido: err = %v", err)
	}
}

func TestConfirmTargeting_WritesTheWholeTargetingWithTheChange(t *testing.T) {
	reader := &fakeReader{targeting: adSetTargeting(t, domain.CampaignActive, womenAR)}
	store := memstore.New()
	p, err := NewProposeTargeting(reader, store, testAccount).Execute(context.Background(), "201", mustChange(t, "countries:AR,UY"))
	if err != nil {
		t.Fatal(err)
	}
	writer, gate := &fakeWriter{}, &allowGate{}

	if _, err := NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 7, "franco"); err != nil {
		t.Fatal(err)
	}
	c := gate.last
	if c.TargetID != "201" || c.Type != registry.TypeAudienceChange || c.MainValue != "countries:AR,UY" || c.Cost.Cents != 0 ||
		len(c.Variables) != 1 || c.Variables[0] != registry.VariableAudience {
		t.Errorf("cambio para los frenos = %+v", c)
	}
	sent := writer.gotTargeting
	if writer.gotID != "201" || sent.Current(domain.DimCountries) != "countries:AR,UY" || sent.Current(domain.DimGender) != "gender:female" ||
		sent.Raw()["publisher_platforms"] == nil {
		t.Errorf("se mandó %v", sent.Raw())
	}
}

func TestConfirmTargeting_AppliesOverTheFreshTargeting(t *testing.T) {
	reader := &fakeReader{targeting: adSetTargeting(t, domain.CampaignActive, womenAR)}
	store := memstore.New()
	p, _ := NewProposeTargeting(reader, store, testAccount).Execute(context.Background(), "201", mustChange(t, "age:25-45"))
	// Entre propose y confirm alguien cambió otra cosa (el sexo): se respeta.
	reader.targeting = adSetTargeting(t, domain.CampaignActive, `{"age_min":18,"age_max":65,"geo_locations":{"countries":["AR"]}}`)
	writer := &fakeWriter{}

	if _, err := NewConfirmProposal(store, reader, writer, &allowGate{}, nil).Execute(context.Background(), p.ID, 7, "franco"); err != nil {
		t.Fatal(err)
	}
	if writer.gotTargeting.Current(domain.DimGender) != "gender:all" || writer.gotTargeting.Current(domain.DimAge) != "age:25-45" {
		t.Errorf("se mandó %v", writer.gotTargeting.Raw())
	}
}

func TestConfirmTargeting_RefusesWhenThatDimensionChanged(t *testing.T) {
	reader := &fakeReader{targeting: adSetTargeting(t, domain.CampaignActive, womenAR)}
	store := memstore.New()
	p, _ := NewProposeTargeting(reader, store, testAccount).Execute(context.Background(), "201", mustChange(t, "age:25-45"))
	reader.targeting = adSetTargeting(t, domain.CampaignActive, `{"age_min":30,"age_max":65}`)
	writer, gate := &fakeWriter{}, &allowGate{}

	_, err := NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 7, "franco")
	if !errors.Is(err, domain.ErrTargetingDrifted) || writer.calls != 0 || gate.released != 1 {
		t.Fatalf("err = %v, escrituras = %d, liberadas = %d", err, writer.calls, gate.released)
	}
}

func TestTargetingReads(t *testing.T) {
	reader := &fakeReader{targeting: adSetTargeting(t, domain.CampaignActive, womenAR),
		options: []domain.TargetingOption{{ID: "6003352962957", Name: "Sombrero"}}}
	got, err := NewGetAdSetTargeting(reader).Execute(context.Background(), "201")
	if err != nil || got.Name != "3.1 Todos" {
		t.Fatalf("got %+v, err %v", got, err)
	}
	opts, err := NewSearchTargeting(reader).Execute(context.Background(), domain.TargetingSearch{Kind: domain.SearchInterest, Query: "sombrero"})
	if err != nil || len(opts) != 1 || reader.gotSearch.Query != "sombrero" {
		t.Fatalf("opts %+v, err %v", opts, err)
	}
}

func TestTargeting_RadiusLocationIsWarnedAndGuarded(t *testing.T) {
	radius := `{"age_min":18,"age_max":65,"geo_locations":{"custom_locations":[{"name":"San Gabriel","latitude":-34.38,"longitude":-58.69,"radius":20,"distance_unit":"kilometer"}]}}`
	reader := &fakeReader{targeting: adSetTargeting(t, domain.CampaignActive, radius)}
	store := memstore.New()
	p, err := NewProposeTargeting(reader, store, testAccount).Execute(context.Background(), "201", mustChange(t, "countries:AR"))
	if err != nil || len(p.Targeting.ReplacedLocations) != 1 || p.Targeting.ReplacedLocations[0] != "San Gabriel a 20 km" {
		t.Fatalf("p = %+v, err = %v", p.Targeting, err)
	}
	// Alguien cambió el radio a 30 km: la ubicación ya no es la que vio Franco.
	reader.targeting = adSetTargeting(t, domain.CampaignActive, strings.Replace(radius, `"radius":20`, `"radius":30`, 1))
	writer, gate := &fakeWriter{}, &allowGate{}
	_, err = NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 7, "franco")
	if !errors.Is(err, domain.ErrTargetingDrifted) || writer.calls != 0 {
		t.Fatalf("err = %v, escrituras = %d", err, writer.calls)
	}
}

func TestConfirmTargeting_RefusesWhenAdvantageWasTurnedOn(t *testing.T) {
	reader := &fakeReader{targeting: adSetTargeting(t, domain.CampaignActive, womenAR)}
	store := memstore.New()
	p, _ := NewProposeTargeting(reader, store, testAccount).Execute(context.Background(), "201", mustChange(t, "age:25-45"))
	// Se aprobó un límite de edad; ahora Advantage+ lo haría sugerencia.
	reader.targeting = adSetTargeting(t, domain.CampaignActive,
		`{"age_min":18,"age_max":65,"genders":[2],"geo_locations":{"countries":["AR"]},"targeting_automation":{"advantage_audience":1}}`)
	writer := &fakeWriter{}
	_, err := NewConfirmProposal(store, reader, writer, &allowGate{}, nil).Execute(context.Background(), p.ID, 7, "franco")
	if !errors.Is(err, domain.ErrTargetingDrifted) || writer.calls != 0 {
		t.Fatalf("err = %v, escrituras = %d", err, writer.calls)
	}
}

func TestConfirmTargeting_AudienceReadFailureReleases(t *testing.T) {
	mine := domain.AudienceInfo{ID: "6954459379663", Name: "COMPRADORES 180", Kind: domain.AudienceListCustom, AccountID: "331498724", Ready: true}
	reader := &fakeReader{targeting: adSetTargeting(t, domain.CampaignActive, womenAR), audience: mine}
	store := memstore.New()
	p, err := NewProposeTargeting(reader, store, testAccount).Execute(context.Background(), "201", mustChange(t, "exclude_audiences:6954459379663"))
	if err != nil {
		t.Fatal(err)
	}
	flaky := &audienceFailingReader{fakeReader: reader}
	writer, gate := &fakeWriter{}, &allowGate{}
	_, err = NewConfirmProposal(store, flaky, writer, gate, nil).Execute(context.Background(), p.ID, 7, "franco")
	if err == nil || writer.calls != 0 || gate.released != 1 {
		t.Fatalf("err = %v, escrituras = %d, liberadas = %d", err, writer.calls, gate.released)
	}
}

func TestProposeTargeting_RejectsWhatMetaWouldReject(t *testing.T) {
	excluded := domain.AudienceInfo{ID: "6960823359863", Kind: domain.AudienceListCustom, AccountID: "331498724", Ready: true}
	reader := &fakeReader{targeting: adSetTargeting(t, domain.CampaignActive,
		`{"geo_locations":{"countries":["AR"]},"excluded_custom_audiences":[{"id":"6960823359863"}]}`), audience: excluded}
	_, err := NewProposeTargeting(reader, memstore.New(), testAccount).Execute(context.Background(), "201", mustChange(t, "include_audiences:6960823359863"))
	if !errors.Is(err, domain.ErrInvalidTargeting) || domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("err = %v", err)
	}
}

// audienceFailingReader falla al leer públicos (Meta caída en el confirm).
type audienceFailingReader struct{ *fakeReader }

func (r *audienceFailingReader) GetCustomAudience(context.Context, string) (domain.AudienceInfo, error) {
	return domain.AudienceInfo{}, domain.NewError(domain.KindUpstream, "test", errors.New("caída"))
}
