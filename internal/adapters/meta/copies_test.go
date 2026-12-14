package meta

import (
	"context"
	"encoding/json"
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

func TestCopyAdSet_DeepCopyPausedIntoCampaign(t *testing.T) {
	client, got := captureCreate(t, `{"copied_adset_id":"120000000000020","ad_object_ids":[]}`)

	id, err := client.CopyAdSet(context.Background(), "6994844031663", "6994844030000")

	if err != nil || id != "120000000000020" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	q := got.Form
	if !strings.HasSuffix(got.URL.Path, "/6994844031663/copies") {
		t.Fatalf("path = %s", got.URL.Path)
	}
	if q.Get("campaign_id") != "6994844030000" || q.Get("deep_copy") != "true" || q.Get("status_option") != "PAUSED" {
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
