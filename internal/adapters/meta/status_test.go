package meta

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func TestGetAd_ParsesStatusAndParents(t *testing.T) {
	var gotPath, gotFields string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotFields = r.URL.Path, r.URL.Query().Get("fields")
		w.Write([]byte(`{"id":"301","name":"Video sombreros","status":"ACTIVE","effective_status":"ADSET_PAUSED","adset_id":"s1","campaign_id":"c1"}`))
	})

	ad, err := client.GetAd(context.Background(), "301")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ad.ID != "301" || ad.Name != "Video sombreros" || ad.AdSetID != "s1" || ad.CampaignID != "c1" {
		t.Errorf("anuncio mal parseado: %+v", ad)
	}
	if ad.Status != domain.CampaignActive || ad.EffectiveStatus != "ADSET_PAUSED" || ad.IsPaused() {
		t.Errorf("estado mal parseado: %+v", ad)
	}
	if !strings.HasSuffix(gotPath, "/301") || !strings.Contains(gotFields, "effective_status") {
		t.Errorf("path = %q, fields = %q", gotPath, gotFields)
	}
}

func TestGetAd_RequiresID(t *testing.T) {
	client := newTestClient(t, func(http.ResponseWriter, *http.Request) {
		t.Error("no tiene que llamar a Meta sin id")
	})
	for _, id := range []string{"", "301/insights", "a1"} {
		if _, err := client.GetAd(context.Background(), id); domain.KindOf(err) != domain.KindInvalidInput {
			t.Errorf("GetAd(%q): kind = %q, want invalid_input", id, domain.KindOf(err))
		}
	}
}

func TestUpdateStatus_PostsToTheEntityNode(t *testing.T) {
	cases := []struct {
		name   string
		call   func(*Client) error
		path   string
		status string
	}{
		{"pausar conjunto", func(c *Client) error {
			return c.UpdateAdSetStatus(context.Background(), "201", domain.CampaignPaused)
		}, "/201", "PAUSED"},
		{"activar anuncio", func(c *Client) error {
			return c.UpdateAdStatus(context.Background(), "301", domain.CampaignActive)
		}, "/301", "ACTIVE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotMethod, gotPath, gotStatus string
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotStatus = r.Method, r.URL.Path, r.URL.Query().Get("status")
				w.Write([]byte(`{"success":true}`))
			})
			if err := tc.call(client); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotMethod != http.MethodPost || !strings.HasSuffix(gotPath, tc.path) || gotStatus != tc.status {
				t.Errorf("POST mal armado: %s %s status=%s", gotMethod, gotPath, gotStatus)
			}
		})
	}
}

func TestUpdateStatus_OnlyPausesOrActivates(t *testing.T) {
	client := newTestClient(t, func(http.ResponseWriter, *http.Request) {
		t.Error("no tiene que llamar a Meta")
	})
	for _, err := range []error{
		client.UpdateAdStatus(context.Background(), "301", domain.CampaignDeleted),
		client.UpdateAdSetStatus(context.Background(), "201", domain.CampaignArchived),
		client.UpdateAdStatus(context.Background(), "", domain.CampaignPaused),
		client.UpdateAdStatus(context.Background(), "301/x", domain.CampaignPaused),
	} {
		if domain.KindOf(err) != domain.KindInvalidInput {
			t.Errorf("kind = %q (%v), want invalid_input", domain.KindOf(err), err)
		}
	}
}
