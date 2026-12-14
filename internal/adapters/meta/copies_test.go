package meta

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

type sentRename struct {
	Strategy string `json:"rename_strategy"`
	Suffix   string `json:"rename_suffix"`
}

func TestCopyAd_SendsPausedCopyToDestination(t *testing.T) {
	client, got := captureCreate(t, `{"copied_ad_id":"120000000000010"}`)

	id, err := client.CopyAd(context.Background(), "6994844031001", "6994844031663")

	if err != nil || id != "120000000000010" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	q := got.Form
	if got.Method != http.MethodPost || !strings.HasSuffix(got.URL.Path, "/6994844031001/copies") {
		t.Fatalf("%s %s", got.Method, got.URL.Path)
	}
	if q.Get("adset_id") != "6994844031663" || q.Get("status_option") != "PAUSED" {
		t.Errorf("adset_id=%q status_option=%q", q.Get("adset_id"), q.Get("status_option"))
	}
	var rn sentRename
	if err := json.Unmarshal([]byte(q.Get("rename_options")), &rn); err != nil || rn.Suffix == "" {
		t.Errorf("rename_options = %q, err = %v", q.Get("rename_options"), err)
	}
}

// Sin deep_copy: Meta copia menos de 3 objetos por pedido, así que los
// anuncios se copian aparte, uno por uno.
func TestCopyAdSet_ShallowCopyPausedIntoCampaign(t *testing.T) {
	client, got := captureCreate(t, `{"copied_adset_id":"120000000000020","ad_object_ids":[]}`)

	id, err := client.CopyAdSet(context.Background(), "6994844031663", "6994844030000")

	if err != nil || id != "120000000000020" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	q := got.Form
	if !strings.HasSuffix(got.URL.Path, "/6994844031663/copies") {
		t.Fatalf("path = %s", got.URL.Path)
	}
	if q.Get("campaign_id") != "6994844030000" || q.Get("deep_copy") != "false" || q.Get("status_option") != "PAUSED" {
		t.Errorf("campaign_id=%q deep_copy=%q status_option=%q", q.Get("campaign_id"), q.Get("deep_copy"), q.Get("status_option"))
	}
	var rn sentRename
	if err := json.Unmarshal([]byte(q.Get("rename_options")), &rn); err != nil || rn.Strategy != "ONLY_TOP_LEVEL_RENAME" {
		t.Errorf("rename_options = %q, err = %v", q.Get("rename_options"), err)
	}
}

func TestCopies_RejectBadIDsWithoutCallingMeta(t *testing.T) {
	called := false
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { called = true })

	if _, err := client.CopyAd(context.Background(), "abc", "6994844031663"); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("CopyAd id malo: %v", err)
	}
	if _, err := client.CopyAdSet(context.Background(), "6994844031663", "x"); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("CopyAdSet destino malo: %v", err)
	}
	if called {
		t.Error("no tiene que llamar a Meta con ids inválidos")
	}
}

func TestCopies_MissingIDInReplyIsUpstream(t *testing.T) {
	client, _ := captureCreate(t, `{"success":true}`)

	if _, err := client.CopyAd(context.Background(), "6994844031001", "6994844031663"); domain.KindOf(err) != domain.KindUpstream {
		t.Errorf("CopyAd sin id: %v", err)
	}
	if _, err := client.CopyAdSet(context.Background(), "6994844031663", "6994844030000"); domain.KindOf(err) != domain.KindUpstream {
		t.Errorf("CopyAdSet sin id: %v", err)
	}
}

// Meta también lista lo copiado en ad_object_ids; si falta el campo directo,
// el id de la copia sale de ahí (el objeto cuyo source_id es el original).
func TestCopies_FallsBackToAdObjectIDs(t *testing.T) {
	reply := `{"ad_object_ids":[{"ad_object_type":"ad","source_id":"6994844031002","copied_id":"120000000000099"},` +
		`{"ad_object_type":"adset","source_id":"6994844031663","copied_id":"120000000000077"}]}`
	client, _ := captureCreate(t, reply)

	got, err := client.CopyAdSet(context.Background(), "6994844031663", "6994844030000")

	if err != nil || got != "120000000000077" {
		t.Errorf("id de la copia = %q, err = %v", got, err)
	}
}

func TestListAdSetAds_ReadsTheAdsOfASet(t *testing.T) {
	var path string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.Write([]byte(`{"data":[{"id":"6994844031001","name":"Video 1","status":"ACTIVE","adset_id":"6994844031663","campaign_id":"6994844030000"},` +
			`{"id":"6994844031002","name":"Video 2","status":"ARCHIVED","adset_id":"6994844031663","campaign_id":"6994844030000"}]}`))
	})

	ads, err := client.ListAdSetAds(context.Background(), "6994844031663")

	if err != nil || len(ads) != 2 {
		t.Fatalf("ads = %+v, err = %v", ads, err)
	}
	if !strings.HasSuffix(path, "/6994844031663/ads") || ads[1].Status != domain.CampaignArchived || ads[0].AdSetID != "6994844031663" {
		t.Errorf("path = %s, ads = %+v", path, ads)
	}
	if _, err := client.ListAdSetAds(context.Background(), "x"); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("id malo: %v", err)
	}
}

// Los posts promocionados desde Instagram guardan el id viejo del post y Meta
// no los puede copiar (subcódigo 2875138), aunque el post siga publicado.
func TestCopies_InstagramPostRejectionIsClear(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"Invalid parameter","type":"OAuthException","code":100,"error_subcode":2875138,` +
			`"error_user_msg":"El contenido multimedia de Instagram 1 no se corresponde con ningún contenido multimedia existente."}}`))
	})

	_, err := client.CopyAd(context.Background(), "6994844031001", "6994844031663")

	if !errors.Is(err, domain.ErrInstagramPostNotCopyable) || domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("err = %v", err)
	}
}

// La app de Meta del token está en modo desarrollo: Meta no deja crear
// anuncios (subcódigo 1885183).
func TestCopies_AppInDevelopmentModeIsClear(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"Invalid parameter","type":"OAuthException","code":100,"error_subcode":1885183,` +
			`"error_user_msg":"Para crear este anuncio, debe estar en modo público."}}`))
	})

	_, err := client.CopyAd(context.Background(), "6994844031001", "6994844031663")

	if !errors.Is(err, domain.ErrAppInDevelopmentMode) || domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("err = %v", err)
	}
}
