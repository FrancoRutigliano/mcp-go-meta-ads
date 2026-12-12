package meta

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func may(d int) time.Time { return time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC) }

func TestListAdSets_ParsesDeliveryAndLearning(t *testing.T) {
	var gotPath string
	var gotQuery url.Values
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.Query()
		w.Write([]byte(`{"data":[
			{"id":"as1","name":"Frío","status":"ACTIVE","effective_status":"ACTIVE","campaign_id":"c1",
			 "daily_budget":"150000","bid_strategy":"LOWEST_COST_WITHOUT_CAP",
			 "optimization_goal":"POST_ENGAGEMENT","billing_event":"IMPRESSIONS",
			 "learning_stage_info":{"status":"LEARNING","conversions":"12","last_sig_edit_ts":1777593600}},
			{"id":"as2","name":"Cálido","status":"ACTIVE","effective_status":"CAMPAIGN_PAUSED","campaign_id":"c2",
			 "learning_stage_info":{"status":"FAIL","conversions":3}},
			{"id":"as3","name":"Viejo","status":"PAUSED","effective_status":"PAUSED","campaign_id":"c2"}
		]}`))
	})

	sets, err := client.ListAdSets(context.Background(), domain.AdSetQuery{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.HasSuffix(gotPath, "/act_331498724/adsets") {
		t.Errorf("sin campaña debe consultar la cuenta, path = %q", gotPath)
	}
	for _, f := range []string{"effective_status", "learning_stage_info", "bid_strategy", "optimization_goal", "billing_event"} {
		if !strings.Contains(gotQuery.Get("fields"), f) {
			t.Errorf("fields no pide %q: %q", f, gotQuery.Get("fields"))
		}
	}
	if len(sets) != 3 {
		t.Fatalf("esperaba 3 conjuntos, vinieron %d", len(sets))
	}

	first := sets[0]
	if first.Learning.Status != domain.LearningInProgress || first.Learning.Conversions != 12 {
		t.Errorf("aprendizaje mal parseado: %+v", first.Learning)
	}
	if first.Learning.LastSignificantEdit.IsZero() {
		t.Error("la última edición significativa debe venir parseada")
	}
	if first.Delivery.OptimizationGoal != "POST_ENGAGEMENT" || first.Delivery.BidStrategy != "LOWEST_COST_WITHOUT_CAP" ||
		first.Delivery.BillingEvent != "IMPRESSIONS" {
		t.Errorf("configuración de entrega mal parseada: %+v", first.Delivery)
	}
	if sets[1].EffectiveStatus != "CAMPAIGN_PAUSED" || sets[1].Learning.Status != domain.LearningLimited {
		t.Errorf("conjunto 2 mal parseado: %+v", sets[1])
	}
	if sets[2].Learning.Status != domain.LearningUnknown {
		t.Errorf("sin learning_stage_info el estado debe ser desconocido, got %q", sets[2].Learning.Status)
	}
}

func TestListAdSets_TargetsCampaignWhenGiven(t *testing.T) {
	var gotPath string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Write([]byte(`{"data":[]}`))
	})

	if _, err := client.ListAdSets(context.Background(), domain.AdSetQuery{CampaignID: "c9"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasSuffix(gotPath, "/c9/adsets") {
		t.Errorf("path = %q, esperaba los conjuntos de la campaña", gotPath)
	}
}

func TestGetAdSetInsights_LevelAdSetAndFollowsPages(t *testing.T) {
	var calls int
	var firstQuery, secondQuery url.Values
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			firstQuery = r.URL.Query()
			w.Write([]byte(`{"data":[{"adset_id":"as1","adset_name":"Frío","campaign_id":"c1","campaign_name":"Ventas","spend":"100.5","impressions":"2000"}],
				"paging":{"cursors":{"after":"CUR1"},"next":"https://graph.facebook.com/next"}}`))
			return
		}
		secondQuery = r.URL.Query()
		w.Write([]byte(`{"data":[{"adset_id":"as2","adset_name":"Cálido","spend":"50","impressions":"900"}],
			"paging":{"cursors":{"after":"CUR2"}}}`))
	})

	sets, err := client.GetAdSetInsights(context.Background(), domain.AdSetInsightQuery{
		Range: domain.DateRange{Since: may(1), Until: may(31)},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if firstQuery.Get("level") != "adset" {
		t.Errorf("level = %q, esperaba adset", firstQuery.Get("level"))
	}
	if !strings.Contains(firstQuery.Get("fields"), "adset_id") {
		t.Errorf("fields debe pedir adset_id: %q", firstQuery.Get("fields"))
	}
	if calls != 2 || secondQuery.Get("after") != "CUR1" {
		t.Fatalf("debe seguir la paginación con el cursor: calls=%d after=%q", calls, secondQuery.Get("after"))
	}
	if len(sets) != 2 || sets[0].AdSetName != "Frío" || sets[0].Metrics.Spend != 100.5 || sets[1].AdSetID != "as2" {
		t.Errorf("conjuntos mal parseados: %+v", sets)
	}
}

func TestGetAdSetInsights_InvalidRangeNeverReachesMeta(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("no debería llegar a Meta")
	})
	_, err := client.GetAdSetInsights(context.Background(), domain.AdSetInsightQuery{
		Range: domain.DateRange{Since: may(31), Until: may(1)},
	})
	if domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("Kind = %v, esperaba invalid_input", domain.KindOf(err))
	}
}

func TestGetDailyInsights_RequestsOneDayIncrementPerLevel(t *testing.T) {
	cases := []struct {
		level     domain.InsightLevel
		row       string
		wantID    string
		wantName  string
		wantField string
	}{
		{domain.LevelCampaignInsights, `"campaign_id":"c1","campaign_name":"Ventas"`, "c1", "Ventas", "campaign_id"},
		{domain.LevelAdSetInsights, `"adset_id":"as1","adset_name":"Frío"`, "as1", "Frío", "adset_id"},
		{domain.LevelAdInsights, `"ad_id":"a1","ad_name":"Piluso"`, "a1", "Piluso", "ad_id"},
	}
	for _, c := range cases {
		t.Run(string(c.level), func(t *testing.T) {
			var got url.Values
			var gotPath string
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				got, gotPath = r.URL.Query(), r.URL.Path
				w.Write([]byte(`{"data":[{` + c.row + `,"date_start":"2026-05-02","date_stop":"2026-05-02","spend":"10","inline_link_clicks":"4"}]}`))
			})

			series, err := client.GetDailyInsights(context.Background(), domain.DailyQuery{
				Level: c.level, EntityID: "x1", Range: domain.DateRange{Since: may(1), Until: may(7)},
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Get("time_increment") != "1" || got.Get("level") != string(c.level) {
				t.Errorf("time_increment=%q level=%q", got.Get("time_increment"), got.Get("level"))
			}
			if !strings.Contains(got.Get("fields"), c.wantField) {
				t.Errorf("fields debe incluir %q: %q", c.wantField, got.Get("fields"))
			}
			if !strings.HasSuffix(gotPath, "/x1/insights") {
				t.Errorf("con EntityID debe consultar esa entidad, path=%q", gotPath)
			}
			points := series.Points
			if len(points) != 1 || points[0].EntityID != c.wantID || points[0].EntityName != c.wantName ||
				!points[0].Date.Equal(may(2)) || points[0].Metrics.LinkClicks != 4 {
				t.Errorf("punto mal parseado: %+v", points)
			}
		})
	}
}

func TestGetDailyInsights_RejectsInvalidQuery(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("no debería llegar a Meta")
	})
	_, err := client.GetDailyInsights(context.Background(), domain.DailyQuery{
		Level: "account", Range: domain.DateRange{Since: may(1), Until: may(2)},
	})
	if domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("Kind = %v, esperaba invalid_input", domain.KindOf(err))
	}
}

func TestGetAllPages_StopsAtPageCap(t *testing.T) {
	var calls int
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Write([]byte(`{"data":[{"adset_id":"x"}],"paging":{"cursors":{"after":"MORE` + strings.Repeat("x", calls) + `"},"next":"https://graph.facebook.com/next"}}`))
	})

	_, err := client.GetAdSetInsights(context.Background(), domain.AdSetInsightQuery{
		Range: domain.DateRange{Since: may(1), Until: may(2)},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != maxPages {
		t.Errorf("calls = %d, esperaba el tope de %d páginas", calls, maxPages)
	}
}

func TestListAdSets_ToleratesFloatIntegers(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"id":"as1","status":"ACTIVE",
			"learning_stage_info":{"status":"LEARNING","conversions":"12.0","last_sig_edit_ts":1.7775936e9}}]}`))
	})

	sets, err := client.ListAdSets(context.Background(), domain.AdSetQuery{})
	if err != nil {
		t.Fatalf("un entero con decimales no debe romper todo el listado: %v", err)
	}
	if sets[0].Learning.Conversions != 12 || sets[0].Learning.LastSignificantEdit.IsZero() {
		t.Errorf("aprendizaje mal parseado: %+v", sets[0].Learning)
	}
}

func TestGetDailyInsights_DropsRowsWithoutDateOrEntity(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[
			{"campaign_id":"c1","date_start":"2026-05-02","spend":"10"},
			{"campaign_id":"c1","date_start":"no-es-fecha","spend":"10"},
			{"date_start":"2026-05-03","spend":"10"}
		]}`))
	})

	series, err := client.GetDailyInsights(context.Background(), domain.DailyQuery{
		Level: domain.LevelCampaignInsights, Range: domain.DateRange{Since: may(1), Until: may(7)},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(series.Points) != 1 || series.Points[0].EntityID != "c1" {
		t.Errorf("sólo debe quedar la fila completa: %+v", series.Points)
	}
}

func TestGetDailyInsights_ReportsTruncationAtPageCap(t *testing.T) {
	var calls int
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Write([]byte(`{"data":[{"campaign_id":"c1","date_start":"2026-05-02"}],
			"paging":{"cursors":{"after":"C` + strings.Repeat("x", calls) + `"},"next":"https://graph.facebook.com/next"}}`))
	})

	series, err := client.GetDailyInsights(context.Background(), domain.DailyQuery{
		Level: domain.LevelCampaignInsights, Range: domain.DateRange{Since: may(1), Until: may(7)},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !series.Truncated {
		t.Error("al llegar al tope de páginas la serie debe marcarse como incompleta")
	}
}

func TestFetchAllPages_StopsWhenCursorRepeats(t *testing.T) {
	var calls int
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Write([]byte(`{"data":[{"adset_id":"x"}],"paging":{"cursors":{"after":"SAME"},"next":"https://graph.facebook.com/next"}}`))
	})

	if _, err := client.GetAdSetInsights(context.Background(), domain.AdSetInsightQuery{
		Range: domain.DateRange{Since: may(1), Until: may(2)},
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 2 {
		t.Errorf("calls = %d: con el cursor repetido debe cortar en la segunda página", calls)
	}
}
