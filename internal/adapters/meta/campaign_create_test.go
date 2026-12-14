package meta

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func TestCreateCampaign_SalesPausedWithoutCampaignBudget(t *testing.T) {
	client, got := captureCreate(t, `{"id":"120000000000100"}`)

	id, err := client.CreateCampaign(context.Background(), "Ventas gorras")

	if err != nil || id != "120000000000100" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if got.Method != http.MethodPost || !strings.HasSuffix(got.URL.Path, "/act_331498724/campaigns") {
		t.Fatalf("%s %s", got.Method, got.URL.Path)
	}
	q := got.Form
	want := map[string]string{
		"name": "Ventas gorras", "objective": "OUTCOME_SALES", "status": "PAUSED",
		"special_ad_categories": "[]", "is_adset_budget_sharing_enabled": "false",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	if q.Has("daily_budget") {
		t.Error("el presupuesto va en el conjunto, no en la campaña")
	}
}

func TestCreateAdSet_PausedPurchaseOptimizedWithPixel(t *testing.T) {
	client, got := captureCreate(t, `{"id":"120000000000200"}`)
	in := domain.NewAdSet{CampaignID: "120000000000100", Name: "Ventas - conjunto",
		DailyBudget: domain.MoneyFromPesos(5000), Targeting: domain.BaseCampaignTargeting(), PixelID: "2168842219931692"}

	id, err := client.CreateAdSet(context.Background(), in)

	if err != nil || id != "120000000000200" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if !strings.HasSuffix(got.URL.Path, "/act_331498724/adsets") {
		t.Fatalf("path = %s", got.URL.Path)
	}
	q := got.Form
	want := map[string]string{
		"campaign_id": "120000000000100", "name": "Ventas - conjunto", "status": "PAUSED",
		"daily_budget": "500000", "billing_event": "IMPRESSIONS", "optimization_goal": "OFFSITE_CONVERSIONS",
		"bid_strategy": "LOWEST_COST_WITHOUT_CAP",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	var po struct {
		PixelID string `json:"pixel_id"`
		Event   string `json:"custom_event_type"`
	}
	if err := json.Unmarshal([]byte(q.Get("promoted_object")), &po); err != nil || po.PixelID != "2168842219931692" || po.Event != "PURCHASE" {
		t.Errorf("promoted_object = %q, err = %v", q.Get("promoted_object"), err)
	}
	var tg map[string]any
	if err := json.Unmarshal([]byte(q.Get("targeting")), &tg); err != nil || tg["geo_locations"] == nil {
		t.Errorf("targeting = %q, err = %v", q.Get("targeting"), err)
	}
}

func TestCreateCampaignAndAdSet_RejectBadInputWithoutCallingMeta(t *testing.T) {
	called := false
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { called = true })
	ctx := context.Background()

	if _, err := client.CreateCampaign(ctx, "  "); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("campaña sin nombre: %v", err)
	}
	bad := []domain.NewAdSet{
		{CampaignID: "x", Name: "n", DailyBudget: domain.MoneyFromPesos(1), Targeting: domain.BaseCampaignTargeting(), PixelID: "1"},
		{CampaignID: "1", Name: "n", DailyBudget: domain.MoneyFromPesos(1), Targeting: domain.BaseCampaignTargeting(), PixelID: "p"},
		{CampaignID: "1", Name: "n", Targeting: domain.BaseCampaignTargeting(), PixelID: "1"},
		{CampaignID: "1", Name: "", DailyBudget: domain.MoneyFromPesos(1), Targeting: domain.BaseCampaignTargeting(), PixelID: "1"},
	}
	for i, in := range bad {
		if _, err := client.CreateAdSet(ctx, in); domain.KindOf(err) != domain.KindInvalidInput {
			t.Errorf("conjunto malo %d: %v", i, err)
		}
	}
	if called {
		t.Error("no tiene que llamar a Meta con datos inválidos")
	}
}

func TestCreateCampaign_NoIDInReplyIsUpstream(t *testing.T) {
	client, _ := captureCreate(t, `{"success":true}`)

	_, err := client.CreateCampaign(context.Background(), "Ventas")

	if domain.KindOf(err) != domain.KindUpstream {
		t.Errorf("err = %v, want KindUpstream", err)
	}
}
