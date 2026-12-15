package meta

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

const feedAd = `{"id":"6960821350263","name":"Reel GRWM","status":"PAUSED","effective_status":"PAUSED",
 "adset_id":"6960821350463","campaign_id":"6960821349863","creative":{
 "id":"2078461906387043","name":"Más Hats creativo",
 "object_story_spec":{"page_id":"105233628432336","video_data":{"video_id":"2851905245165599",
  "call_to_action":{"type":"SHOP_NOW","value":{"link":"https://www.mashats.com.ar/"}},"image_hash":"8d8d"}},
 "asset_feed_spec":{"bodies":[{"text":"uno"},{"text":"dos"}],"titles":[{"text":"Más Hats"}],"optimization_type":"DEGREES_OF_FREEDOM"},
 "degrees_of_freedom_spec":{"creative_features_spec":{"standard_enhancements":{"enroll_status":"OPT_IN"},"video_auto_crop":{"enroll_status":"OPT_IN"}}}}}`

const linkAd = `{"id":"6960821350263","name":"Foto boinas","status":"ACTIVE","effective_status":"ACTIVE",
 "adset_id":"6960821350463","campaign_id":"6960821349863","creative":{
 "id":"555","object_story_spec":{"page_id":"1","link_data":{"link":"https://www.mashats.com.ar/boinas","message":"Viejo","name":"Boinas","image_hash":"ab"}}}}`

const postAd = `{"id":"6960821350263","name":"Post","status":"PAUSED","effective_status":"PAUSED",
 "adset_id":"6960821350463","campaign_id":"6960821349863","creative":{"id":"777","effective_object_story_id":"1_2"}}`

func TestGetAdCopy_ReadsTextsFromVariantsOrSpec(t *testing.T) {
	tests := []struct {
		name          string
		reply         string
		wantPrimary   []string
		wantHeadlines []string
		wantEditable  bool
		wantCreative  string
	}{
		{"con variantes", feedAd, []string{"uno", "dos"}, []string{"Más Hats"}, true, "2078461906387043"},
		{"link_data", linkAd, []string{"Viejo"}, []string{"Boinas"}, true, "555"},
		{"publicación", postAd, nil, nil, false, "777"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := routeMeta(t, map[string]string{"GET /6960821350263": tt.reply})

			got, err := client.GetAdCopy(context.Background(), "6960821350263")

			if err != nil {
				t.Fatal(err)
			}
			if got.Ad.ID != "6960821350263" || got.Ad.AdSetID != "6960821350463" || got.CreativeID != tt.wantCreative {
				t.Errorf("ad = %+v creative = %q", got.Ad, got.CreativeID)
			}
			if !slices.Equal(got.PrimaryTexts, tt.wantPrimary) || !slices.Equal(got.Headlines, tt.wantHeadlines) || got.TextEditable != tt.wantEditable {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestUpdateAdCopy_VariantsCollapseIntoContentAndAdPointsToNewCreative(t *testing.T) {
	tests := []struct {
		name      string
		change    domain.CopyChange
		wantMsg   string
		wantTitle string
	}{
		{"los dos", domain.CopyChange{PrimaryText: "Nuevo texto", Headline: "Nuevo título"}, "Nuevo texto", "Nuevo título"},
		{"sólo el texto: el título queda con su primera variante", domain.CopyChange{PrimaryText: "Nuevo texto"}, "Nuevo texto", "Más Hats"},
		{"sólo el título: el texto queda con su primera variante", domain.CopyChange{Headline: "Nuevo título"}, "uno", "Nuevo título"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, calls := routeMeta(t, map[string]string{
				"GET /6960821350263":              feedAd,
				"POST /act_331498724/adcreatives": `{"id":"120000000000500"}`,
				"POST /6960821350263":             `{"success":true}`,
			})

			id, err := client.UpdateAdCopy(context.Background(), "6960821350263", tt.change)

			if err != nil || id != "120000000000500" {
				t.Fatalf("id = %q, err = %v", id, err)
			}
			cr, ok := lastPost(calls(), "/adcreatives")
			if !ok {
				t.Fatal("no creó el creativo")
			}
			if cr.Form.Has("asset_feed_spec") {
				t.Error("con un solo texto por campo Meta rechaza las variantes: no se mandan")
			}
			var spec struct {
				Video map[string]any `json:"video_data"`
			}
			if err := json.Unmarshal([]byte(cr.Form.Get("object_story_spec")), &spec); err != nil {
				t.Fatal(err)
			}
			if spec.Video["message"] != tt.wantMsg || spec.Video["title"] != tt.wantTitle || spec.Video["video_id"] != "2851905245165599" {
				t.Errorf("video_data = %v", spec.Video)
			}
			if !strings.Contains(cr.Form.Get("object_story_spec"), "SHOP_NOW") {
				t.Errorf("el link y el botón se mantienen: %s", cr.Form.Get("object_story_spec"))
			}
			if strings.Contains(cr.Form.Get("degrees_of_freedom_spec"), "standard_enhancements") {
				t.Error("la mejora vieja no va en el creativo nuevo")
			}
			ad, ok := lastPost(calls(), "/6960821350263")
			if !ok || ad.Form.Get("creative") != `{"creative_id":"120000000000500"}` {
				t.Fatalf("anuncio = %+v", ad.Form)
			}
			if ad.Form.Has("status") || ad.Form.Has("name") {
				t.Error("sólo cambia el creativo del anuncio")
			}
		})
	}
}

func TestUpdateAdCopy_LinkDataOnlyTouchesWhatChanges(t *testing.T) {
	client, calls := routeMeta(t, map[string]string{
		"GET /6960821350263":              linkAd,
		"POST /act_331498724/adcreatives": `{"id":"120000000000500"}`,
		"POST /6960821350263":             `{"success":true}`,
	})

	if _, err := client.UpdateAdCopy(context.Background(), "6960821350263", domain.CopyChange{PrimaryText: "Nuevo"}); err != nil {
		t.Fatal(err)
	}

	cr, _ := lastPost(calls(), "/adcreatives")
	var spec struct {
		LinkData map[string]any `json:"link_data"`
	}
	if err := json.Unmarshal([]byte(cr.Form.Get("object_story_spec")), &spec); err != nil {
		t.Fatal(err)
	}
	if spec.LinkData["message"] != "Nuevo" || spec.LinkData["name"] != "Boinas" || spec.LinkData["link"] != "https://www.mashats.com.ar/boinas" {
		t.Errorf("link_data = %v", spec.LinkData)
	}
}

func TestUpdateAdCopy_PostTextIsNotEditable(t *testing.T) {
	client, calls := routeMeta(t, map[string]string{"GET /6960821350263": postAd})

	_, err := client.UpdateAdCopy(context.Background(), "6960821350263", domain.CopyChange{PrimaryText: "x"})

	if !errors.Is(err, domain.ErrCopyNotEditable) || domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("err = %v", err)
	}
	if _, ok := lastPost(calls(), "/adcreatives"); ok {
		t.Error("no tenía que crear nada")
	}
}

func TestUpdateAdCopy_RejectedCreativeLeavesAdUntouched(t *testing.T) {
	client, calls := routeMeta(t, map[string]string{"GET /6960821350263": linkAd})

	if _, err := client.UpdateAdCopy(context.Background(), "6960821350263", domain.CopyChange{PrimaryText: "x"}); err == nil {
		t.Fatal("tenía que fallar")
	}
	if _, ok := lastPost(calls(), "/6960821350263"); ok {
		t.Error("sin creativo nuevo no se toca el anuncio")
	}
}

func TestAdCopy_RejectsBadInputWithoutCallingMeta(t *testing.T) {
	client, calls := routeMeta(t, map[string]string{})
	ctx := context.Background()

	if _, err := client.GetAdCopy(ctx, "abc"); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("GetAdCopy err = %v", err)
	}
	if _, err := client.UpdateAdCopy(ctx, "abc", domain.CopyChange{PrimaryText: "x"}); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("UpdateAdCopy id err = %v", err)
	}
	if _, err := client.UpdateAdCopy(ctx, "6960821350263", domain.CopyChange{}); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("UpdateAdCopy vacío err = %v", err)
	}
	if len(calls()) != 0 {
		t.Errorf("llamó a Meta %d veces", len(calls()))
	}
}
