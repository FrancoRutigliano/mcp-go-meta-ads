package meta

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// sentCall es un pedido que recibió el Meta de prueba.
type sentCall struct {
	Method string
	Path   string
	Form   url.Values
}

// routeMeta responde según "MÉTODO sufijo-de-ruta" y guarda cada pedido en orden.
// Una ruta sin respuesta devuelve un error 400 de Meta.
func routeMeta(t *testing.T, routes map[string]string) (*Client, func() []sentCall) {
	t.Helper()
	var mu sync.Mutex
	var calls []sentCall
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		form := formOf(r)
		mu.Lock()
		calls = append(calls, sentCall{Method: r.Method, Path: r.URL.Path, Form: form})
		mu.Unlock()
		for key, reply := range routes {
			method, suffix, _ := strings.Cut(key, " ")
			if r.Method == method && strings.HasSuffix(r.URL.Path, suffix) {
				w.Write([]byte(reply))
				return
			}
		}
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"Invalid parameter","type":"OAuthException","code":100}}`))
	})
	return client, func() []sentCall {
		mu.Lock()
		defer mu.Unlock()
		return append([]sentCall(nil), calls...)
	}
}

func lastPost(calls []sentCall, suffix string) (sentCall, bool) {
	for i := len(calls) - 1; i >= 0; i-- {
		if calls[i].Method == http.MethodPost && strings.HasSuffix(calls[i].Path, suffix) {
			return calls[i], true
		}
	}
	return sentCall{}, false
}

const legacyVideoAd = `{"id":"6960821350263","name":"Reel GRWM","creative":{
 "id":"2078461906387043","name":"Más Hats creativo",
 "effective_object_story_id":"105233628432336_1269007748728388",
 "object_story_spec":{"page_id":"105233628432336","instagram_user_id":"17841405909592685",
  "video_data":{"video_id":"2851905245165599","call_to_action":{"type":"WATCH_MORE","value":{"link":"https://www.mashats.com.ar/"}},
   "image_url":"https://www.facebook.com/ads/image/?d=x","image_hash":"8d8d73771d0f3e9b1a0b017b44caadda"}},
 "asset_feed_spec":{"bodies":[{"text":"uno"},{"text":"dos"}],"optimization_type":"DEGREES_OF_FREEDOM"},
 "url_tags":"utm_source=meta_ads",
 "degrees_of_freedom_spec":{"creative_features_spec":{
  "standard_enhancements":{"enroll_status":"OPT_IN"},
  "video_auto_crop":{"enroll_status":"OPT_IN"},
  "text_optimizations":{"enroll_status":"OPT_OUT","customizations":{"text_extraction":{"enroll_status":"OPT_OUT"}}}}}}}`

func TestCopyAd_CleanCreativeUsesMetaCopy(t *testing.T) {
	client, calls := routeMeta(t, map[string]string{
		"GET /6994844031001":         `{"id":"6994844031001","name":"Ad","creative":{"id":"1","degrees_of_freedom_spec":{"creative_features_spec":{"standard_enhancements":{"enroll_status":"OPT_OUT"}}}}}`,
		"POST /6994844031001/copies": `{"copied_ad_id":"120000000000010"}`,
	})

	id, err := client.CopyAd(context.Background(), "6994844031001", "6994844031663")

	if err != nil || id != "120000000000010" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if _, ok := lastPost(calls(), "/adcreatives"); ok {
		t.Error("un creativo sin la opción vieja se copia con /copies, sin crear otro")
	}
}

func TestCopyAd_LegacyCreativeIsRebuiltWithoutStandardEnhancements(t *testing.T) {
	client, calls := routeMeta(t, map[string]string{
		"GET /6960821350263":              legacyVideoAd,
		"POST /act_331498724/adcreatives": `{"id":"120000000000500"}`,
		"POST /act_331498724/ads":         `{"id":"120000000000600"}`,
	})

	id, err := client.CopyAd(context.Background(), "6960821350263", "52575071995267")

	if err != nil || id != "120000000000600" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	all := calls()
	if _, ok := lastPost(all, "/copies"); ok {
		t.Fatal("con la opción vieja /copies falla: no hay que llamarlo")
	}
	cr, ok := lastPost(all, "/adcreatives")
	if !ok {
		t.Fatal("no creó el creativo nuevo")
	}
	var dof struct {
		Features map[string]json.RawMessage `json:"creative_features_spec"`
	}
	if err := json.Unmarshal([]byte(cr.Form.Get("degrees_of_freedom_spec")), &dof); err != nil {
		t.Fatalf("degrees_of_freedom_spec = %q: %v", cr.Form.Get("degrees_of_freedom_spec"), err)
	}
	if _, has := dof.Features["standard_enhancements"]; has {
		t.Error("standard_enhancements tiene que salir")
	}
	if _, has := dof.Features["video_auto_crop"]; !has || !strings.Contains(string(dof.Features["text_optimizations"]), "customizations") {
		t.Errorf("las mejoras sueltas se mantienen tal cual: %v", dof.Features)
	}
	oss := cr.Form.Get("object_story_spec")
	if !strings.Contains(oss, `"video_id":"2851905245165599"`) || !strings.Contains(oss, "image_hash") || strings.Contains(oss, "image_url") {
		t.Errorf("object_story_spec = %s (con image_hash, sin image_url)", oss)
	}
	if !strings.Contains(cr.Form.Get("asset_feed_spec"), `"dos"`) || cr.Form.Get("url_tags") != "utm_source=meta_ads" {
		t.Errorf("asset_feed_spec=%q url_tags=%q", cr.Form.Get("asset_feed_spec"), cr.Form.Get("url_tags"))
	}
	if cr.Form.Has("object_story_id") {
		t.Error("con object_story_spec no se manda object_story_id")
	}
	ad, ok := lastPost(all, "/act_331498724/ads")
	if !ok {
		t.Fatal("no creó el anuncio")
	}
	want := map[string]string{"adset_id": "52575071995267", "status": "PAUSED", "name": "Reel GRWM" + copySuffix}
	for k, v := range want {
		if ad.Form.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, ad.Form.Get(k), v)
		}
	}
	var creative struct {
		ID string `json:"creative_id"`
	}
	if err := json.Unmarshal([]byte(ad.Form.Get("creative")), &creative); err != nil || creative.ID != "120000000000500" {
		t.Errorf("creative = %q, err = %v", ad.Form.Get("creative"), err)
	}
}

func TestCopyAd_LegacyCreativeShapes(t *testing.T) {
	tests := []struct {
		name     string
		creative string
		want     map[string]string
		absent   []string
	}{
		{
			name: "publicación de Instagram",
			creative: `{"id":"961746066559276","name":"Boinas","effective_object_story_id":"105233628432336_1283215873974242",
			 "source_instagram_media_id":"18264002416290487","instagram_user_id":"17841405909592685",
			 "contextual_multi_ads":{"enroll_status":"OPT_IN"},
			 "degrees_of_freedom_spec":{"creative_features_spec":{"standard_enhancements":{"enroll_status":"OPT_IN"}}}}`,
			// Desde el post de Instagram Meta pide un link externo que no se
			// puede leer; la publicación de la página ya trae su llamada a la acción.
			want: map[string]string{"object_story_id": "105233628432336_1283215873974242", "instagram_user_id": "17841405909592685",
				"contextual_multi_ads": `{"enroll_status":"OPT_IN"}`},
			absent: []string{"source_instagram_media_id", "object_story_spec", "degrees_of_freedom_spec"},
		},
		{
			name: "publicación de la página",
			creative: `{"id":"5","name":"Post","effective_object_story_id":"105233628432336_99",
			 "degrees_of_freedom_spec":{"creative_features_spec":{"standard_enhancements":{"enroll_status":"OPT_IN"},"inline_comment":{"enroll_status":"OPT_IN"}}}}`,
			want:   map[string]string{"object_story_id": "105233628432336_99"},
			absent: []string{"object_story_spec", "source_instagram_media_id"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, calls := routeMeta(t, map[string]string{
				"GET /6973699509463":              `{"id":"6973699509463","name":"Ad","creative":` + tt.creative + `}`,
				"POST /act_331498724/adcreatives": `{"id":"120000000000500"}`,
				"POST /act_331498724/ads":         `{"id":"120000000000600"}`,
			})

			if _, err := client.CopyAd(context.Background(), "6973699509463", "52575071995267"); err != nil {
				t.Fatal(err)
			}

			cr, ok := lastPost(calls(), "/adcreatives")
			if !ok {
				t.Fatal("no creó el creativo")
			}
			for k, v := range tt.want {
				if cr.Form.Get(k) != v {
					t.Errorf("%s = %q, want %q", k, cr.Form.Get(k), v)
				}
			}
			for _, k := range tt.absent {
				if cr.Form.Has(k) {
					t.Errorf("no tenía que mandar %s (= %q)", k, cr.Form.Get(k))
				}
			}
		})
	}
}

func TestCopyAd_LegacyCreativeRejectedCreatesNoAd(t *testing.T) {
	client, calls := routeMeta(t, map[string]string{"GET /6960821350263": legacyVideoAd})

	_, err := client.CopyAd(context.Background(), "6960821350263", "52575071995267")

	var de *domain.Error
	if !errors.As(err, &de) {
		t.Fatalf("err = %v", err)
	}
	if _, ok := lastPost(calls(), "/act_331498724/ads"); ok {
		t.Error("sin creativo no se crea el anuncio")
	}
}

func TestCopyAd_LegacyCreativeWithoutSourceIsRefused(t *testing.T) {
	client, calls := routeMeta(t, map[string]string{
		"GET /6960821350263": `{"id":"6960821350263","name":"Ad","creative":{"id":"1",
		 "degrees_of_freedom_spec":{"creative_features_spec":{"standard_enhancements":{"enroll_status":"OPT_IN"}}}}}`,
	})

	_, err := client.CopyAd(context.Background(), "6960821350263", "52575071995267")

	if err == nil {
		t.Fatal("sin publicación de origen no se puede rearmar el creativo")
	}
	if _, ok := lastPost(calls(), "/adcreatives"); ok {
		t.Error("no tenía que llamar a Meta para crear")
	}
}

// /copies falla con los posts promocionados desde Instagram (guarda un id viejo
// del post): se rearman siempre, tengan o no la mejora vieja.
func TestCopyAd_InstagramPostIsRebuiltEvenWithoutLegacyFeature(t *testing.T) {
	client, calls := routeMeta(t, map[string]string{
		"GET /6974249475663": `{"id":"6974249475663","name":"SP Hot Hats","creative":{"id":"955353927388595",
		 "effective_object_story_id":"105233628432336_1283758587253304",
		 "source_instagram_media_id":"18101018503997971","instagram_user_id":"17841405909592685",
		 "degrees_of_freedom_spec":{"creative_features_spec":{"standard_enhancements":{"enroll_status":"OPT_OUT"}}}}}`,
		"POST /act_331498724/adcreatives": `{"id":"120000000000500"}`,
		"POST /act_331498724/ads":         `{"id":"120000000000600"}`,
	})

	id, err := client.CopyAd(context.Background(), "6974249475663", "52575071995267")

	if err != nil || id != "120000000000600" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if _, ok := lastPost(calls(), "/copies"); ok {
		t.Error("un post de Instagram no pasa por /copies")
	}
	cr, _ := lastPost(calls(), "/adcreatives")
	if cr.Form.Get("object_story_id") != "105233628432336_1283758587253304" {
		t.Errorf("object_story_id = %q", cr.Form.Get("object_story_id"))
	}
}
