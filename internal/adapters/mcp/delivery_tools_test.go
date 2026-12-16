package mcp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

func TestAdSetPerformanceHandler_ShowsLearningAndDelivery(t *testing.T) {
	fake := &fakeReader{
		adSetIns: []domain.AdSetInsight{
			{AdSetID: "as1", AdSetName: "Público frío", CampaignName: "Posts", Metrics: domain.Metrics{Spend: 1000}},
			{AdSetID: "as2", AdSetName: "Cálidos", Metrics: domain.Metrics{Spend: 500}},
		},
		listed: []domain.AdSet{
			{ID: "as1", EffectiveStatus: "ACTIVE",
				Learning: domain.LearningInfo{Status: domain.LearningInProgress, Conversions: 12},
				Delivery: domain.DeliveryConfig{BidStrategy: "LOWEST_COST_WITHOUT_CAP", OptimizationGoal: "POST_ENGAGEMENT", BillingEvent: "IMPRESSIONS"}},
			{ID: "as2", EffectiveStatus: "CAMPAIGN_PAUSED", Learning: domain.LearningInfo{Status: domain.LearningLimited}},
		},
	}
	h := adSetPerformanceHandler(app.NewGetAdSetPerformance(fake, th(), su()))

	res, err := h(context.Background(), newRequest(map[string]any{}))
	if err != nil || res.IsError {
		t.Fatalf("esperaba éxito: err=%v out=%q", err, resultText(res))
	}
	var got adSetPerformanceDTO
	dataOf(t, res, &got)
	if len(got.AdSets) != 2 || got.ConfigUnavailable {
		t.Fatalf("se esperaban dos conjuntos con su configuración: %+v", got)
	}
	byID := map[string]adSetReportDTO{}
	for _, a := range got.AdSets {
		byID[a.AdSetID] = a
	}
	frio := byID["as1"]
	if frio.AdSetName != "Público frío" || frio.CampaignName != "Posts" || frio.Delivery == nil {
		t.Fatalf("conjunto frío inesperado: %+v", frio)
	}
	if d := frio.Delivery; d.Learning.Status != string(domain.LearningInProgress) || d.Learning.Conversions != 12 ||
		d.OptimizationGoal != "POST_ENGAGEMENT" || d.BidStrategy != "LOWEST_COST_WITHOUT_CAP" {
		t.Errorf("entrega del frío inesperada: %+v", d)
	}
	if d := byID["as2"].Delivery; d == nil || d.Learning.Status != string(domain.LearningLimited) || d.EffectiveStatus != "CAMPAIGN_PAUSED" {
		t.Errorf("entrega de cálidos inesperada: %+v", d)
	}
}

func TestAdSetPerformanceHandler_WarnsWhenConfigMissing(t *testing.T) {
	fake := &adSetConfigFailingReader{fakeReader: fakeReader{
		adSetIns: []domain.AdSetInsight{{AdSetID: "as1", AdSetName: "Frío", Metrics: domain.Metrics{Spend: 10}}},
	}}
	h := adSetPerformanceHandler(app.NewGetAdSetPerformance(fake, th(), su()))

	res, _ := h(context.Background(), newRequest(map[string]any{}))
	if res.IsError {
		t.Fatalf("no debe fallar: %q", resultText(res))
	}
	var got adSetPerformanceDTO
	dataOf(t, res, &got)
	if !got.ConfigUnavailable || got.AdSets[0].Delivery != nil {
		t.Errorf("debe avisar que falta la configuración y no inventarla: %+v", got)
	}
}

// adSetConfigFailingReader falla sólo al leer la configuración de los conjuntos.
type adSetConfigFailingReader struct{ fakeReader }

func (r *adSetConfigFailingReader) ListAdSets(context.Context, domain.AdSetQuery) ([]domain.AdSet, error) {
	return nil, domain.NewError(domain.KindUpstream, "meta.ListAdSets", errors.New("campo no disponible"))
}

func TestAdSetPerformanceHandler_EmptyAndBadRange(t *testing.T) {
	h := adSetPerformanceHandler(app.NewGetAdSetPerformance(&fakeReader{}, th(), su()))

	res, _ := h(context.Background(), newRequest(map[string]any{}))
	var got adSetPerformanceDTO
	dataOf(t, res, &got)
	if got.AdSets == nil || len(got.AdSets) != 0 {
		t.Errorf("sin actividad debe devolver una lista vacía, no null: %s", rawResultText(res))
	}

	res, _ = h(context.Background(), newRequest(map[string]any{"since": "2026-05-01"}))
	if !res.IsError {
		t.Error("un rango incompleto debe ser error")
	}
}

func TestDailyTrendHandler_ShowsDaysAndSustainedRise(t *testing.T) {
	var daily []domain.DailyPoint
	add := func(d int, spend float64) {
		daily = append(daily, domain.DailyPoint{EntityID: "c1", EntityName: "Ventas",
			Date: time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC), Metrics: domain.Metrics{Spend: spend, LinkClicks: 10, Impressions: 1000}})
	}
	for d := 1; d <= 6; d++ {
		add(d, 100)
	}
	add(7, 200)
	add(8, 200)
	add(9, 200)

	h := dailyTrendHandler(app.NewGetDailyTrend(&fakeReader{daily: daily}))
	res, err := h(context.Background(), newRequest(map[string]any{"level": "campaign"}))
	if err != nil || res.IsError {
		t.Fatalf("esperaba éxito: err=%v out=%q", err, resultText(res))
	}
	var got dailyTrendDTO
	dataOf(t, res, &got)
	if len(got.Entities) != 1 {
		t.Fatalf("se esperaba una campaña: %+v", got)
	}
	e := got.Entities[0]
	if e.EntityName != "Ventas" || len(e.Days) != 9 || e.Days[0].Date != "2026-05-01" || e.Days[8].Date != "2026-05-09" {
		t.Errorf("días inesperados: %+v", e.Days)
	}
	if c := e.Days[8].CostPerLinkClick; c == nil || *c != 20 {
		t.Errorf("el costo por clic del 09/05 debería ser 20: %v", c)
	}
	if len(e.Fluctuations) != 1 {
		t.Fatalf("se esperaba una racha: %+v", e.Fluctuations)
	}
	if f := e.Fluctuations[0]; f.From != "2026-05-07" || f.To != "2026-05-09" || f.Direction != "up" || f.AvgDeviationPct != 100 {
		t.Errorf("racha inesperada: %+v", f)
	}
}

func TestDailyTrendHandler_InvalidLevelAndTooFewDays(t *testing.T) {
	h := dailyTrendHandler(app.NewGetDailyTrend(&fakeReader{daily: []domain.DailyPoint{
		{EntityID: "c1", EntityName: "Ventas", Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)},
	}}))

	res, _ := h(context.Background(), newRequest(map[string]any{"level": "account"}))
	if !res.IsError {
		t.Error("un nivel inválido debe ser error")
	}

	res, _ = h(context.Background(), newRequest(map[string]any{"level": "adset"}))
	var got dailyTrendDTO
	dataOf(t, res, &got)
	if len(got.Entities) != 1 || got.Entities[0].Baseline != nil {
		t.Errorf("con pocos días no debe haber referencia: %+v", got)
	}
}

func TestDailyTrend_ReportsTruncation(t *testing.T) {
	d := toDailyTrendDTO(app.DailyTrend{
		Level: domain.LevelAdInsights, Truncated: true,
		Entities: []app.EntityTrend{{EntityID: "a1", EntityName: "Piluso"}},
	})
	if !d.Truncated || d.Level != "ad" || d.Entities[0].Days == nil {
		t.Errorf("debe avisar que la serie está incompleta, con listas vacías y no null: %+v", d)
	}
}

func TestAdSetPerformance_NoDeliveryForMissingAdSet(t *testing.T) {
	d := toAdSetPerformanceDTO(app.AdSetPerformance{Reports: []app.AdSetReport{
		{Insight: domain.AdSetInsight{AdSetID: "viejo", AdSetName: "Archivado"}},
	}})
	if d.ConfigUnavailable || d.AdSets[0].Delivery != nil {
		t.Errorf("un conjunto que ya no está vigente no trae entrega: %+v", d)
	}
}
