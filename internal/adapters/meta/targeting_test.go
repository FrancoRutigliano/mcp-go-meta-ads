package meta

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func TestGetAdSetTargeting_KeepsTheWholeTargeting(t *testing.T) {
	var gotFields string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotFields = formOf(r).Get("fields")
		w.Write([]byte(`{"id":"6960821350463","name":"3.1 Todos","status":"PAUSED","campaign_id":"6960821350263",
		 "targeting":{"age_min":18,"genders":[2],"geo_locations":{"countries":["AR"]},"publisher_platforms":["instagram"]}}`))
	})
	got, err := client.GetAdSetTargeting(context.Background(), "6960821350463")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "3.1 Todos" || got.Status != domain.CampaignPaused || got.CampaignID != "6960821350263" {
		t.Errorf("conjunto mal leído: %+v", got)
	}
	if got.Targeting.Current(domain.DimGender) != "gender:female" || got.Targeting.Raw()["publisher_platforms"] == nil {
		t.Errorf("segmentación incompleta: %v", got.Targeting.Raw())
	}
	if !strings.Contains(gotFields, "targeting") {
		t.Errorf("fields = %q", gotFields)
	}
	if _, err := client.GetAdSetTargeting(context.Background(), "999"); domain.KindOf(err) != domain.KindNotFound {
		t.Errorf("otro id en la respuesta: kind = %q", domain.KindOf(err))
	}
	if _, err := client.GetAdSetTargeting(context.Background(), "1/x"); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("id inválido: kind = %q", domain.KindOf(err))
	}
}

func TestSearchTargeting(t *testing.T) {
	cases := []struct {
		name      string
		search    domain.TargetingSearch
		reply     string
		wantType  string
		wantLoc   string
		wantFirst domain.TargetingOption
	}{
		{"interés", domain.TargetingSearch{Kind: domain.SearchInterest, Query: "sombrero"},
			`{"data":[{"id":"6003352962957","name":"Sombrero","audience_size_lower_bound":1000,"audience_size_upper_bound":2000,"path":["Compras","Sombrero"]}]}`,
			"adinterest", "", domain.TargetingOption{ID: "6003352962957", Name: "Sombrero", Detail: "Compras > Sombrero", SizeLow: 1000, SizeHigh: 2000}},
		{"región", domain.TargetingSearch{Kind: domain.SearchRegion, Query: "buenos", Country: "AR"},
			`{"data":[{"key":"97","name":"Buenos Aires","type":"region","country_name":"Argentina"}]}`,
			"adgeolocation", `["region"]`, domain.TargetingOption{ID: "97", Name: "Buenos Aires", Detail: "Argentina", SizeLow: -1, SizeHigh: -1}},
		{"ciudad", domain.TargetingSearch{Kind: domain.SearchCity, Query: "pilar", Country: "AR"},
			`{"data":[{"key":"85015","name":"Pilar","type":"city","region":"Buenos Aires","country_name":"Argentina"}]}`,
			"adgeolocation", `["city"]`, domain.TargetingOption{ID: "85015", Name: "Pilar", Detail: "Buenos Aires, Argentina", SizeLow: -1, SizeHigh: -1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var q map[string][]string
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				q = formOf(r)
				w.Write([]byte(tc.reply))
			})
			got, err := client.SearchTargeting(context.Background(), tc.search)
			if err != nil || len(got) != 1 || got[0] != tc.wantFirst {
				t.Fatalf("got %+v, err %v", got, err)
			}
			if q["type"][0] != tc.wantType || q["q"][0] != tc.search.Query {
				t.Errorf("query = %v", q)
			}
			if tc.wantLoc != "" && (q["location_types"][0] != tc.wantLoc || q["country_code"][0] != "AR") {
				t.Errorf("query = %v", q)
			}
		})
	}
}

func TestSearchTargeting_RejectsBadInput(t *testing.T) {
	client := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("no tiene que llamar a Meta") })
	for _, s := range []domain.TargetingSearch{
		{Kind: "otro", Query: "x"}, {Kind: domain.SearchInterest, Query: " "},
		{Kind: domain.SearchCity, Query: "pilar", Country: "ARG"},
	} {
		if _, err := client.SearchTargeting(context.Background(), s); domain.KindOf(err) != domain.KindInvalidInput {
			t.Errorf("%+v: kind = %q", s, domain.KindOf(err))
		}
	}
}

func TestUpdateAdSetTargeting_PostsTheWholeTargeting(t *testing.T) {
	var method, path, sent, rawQuery string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		rawQuery = r.URL.RawQuery
		method, path, sent = r.Method, r.URL.Path, formOf(r).Get("targeting")
		w.Write([]byte(`{"success":true}`))
	})
	tg := domain.NewTargeting(map[string]any{"age_min": float64(25), "publisher_platforms": []any{"instagram"}})
	if err := client.UpdateAdSetTargeting(context.Background(), "6960821350463", tg); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(sent), &got); err != nil || got["age_min"] != float64(25) || got["publisher_platforms"] == nil {
		t.Errorf("targeting = %q", sent)
	}
	if method != http.MethodPost || !strings.HasSuffix(path, "/6960821350463") {
		t.Errorf("%s %s", method, path)
	}
	if rawQuery != "" {
		t.Errorf("la segmentación va en el cuerpo, no en la URL: %q", rawQuery)
	}
	if err := client.UpdateAdSetTargeting(context.Background(), "x", tg); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("id inválido: kind = %q", domain.KindOf(err))
	}
}

func TestGetAdSetTargeting_RefusesIncompleteTargeting(t *testing.T) {
	for name, reply := range map[string]string{
		"sin targeting": `{"id":"201","name":"x","status":"PAUSED","campaign_id":"101"}`,
		"sin ubicación": `{"id":"201","name":"x","status":"PAUSED","campaign_id":"101","targeting":{"age_min":18}}`,
	} {
		client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(reply)) })
		if _, err := client.GetAdSetTargeting(context.Background(), "201"); domain.KindOf(err) != domain.KindUpstream {
			t.Errorf("%s: kind = %q", name, domain.KindOf(err))
		}
	}
}

func TestGetAdSetTargeting_KeepsLargeNumbers(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"id":"201","status":"PAUSED","campaign_id":"101","targeting":{"geo_locations":{"countries":["AR"]},"x":{"id":120330000012345678}}}`))
	})
	got, err := client.GetAdSetTargeting(context.Background(), "201")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got.Targeting.Raw())
	if !strings.Contains(string(b), "120330000012345678") {
		t.Errorf("se corrompió el número: %s", b)
	}
}
