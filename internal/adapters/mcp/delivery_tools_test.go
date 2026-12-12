package mcp

import (
	"context"
	"errors"
	"strings"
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
	out := resultText(res)
	for _, want := range []string{
		"Público frío", "Posts",
		"en aprendizaje", "preliminar",
		"aprendizaje limitado",
		"campaña pausada",
		"interacción con la publicación", "volumen más alto",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en la salida:\n%s", want, out)
		}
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
	if !strings.Contains(resultText(res), "No pude leer la fase de aprendizaje") {
		t.Errorf("debe avisar que falta la fase de aprendizaje: %q", resultText(res))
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
	if !strings.Contains(resultText(res), "No hubo conjuntos de anuncios con actividad") {
		t.Errorf("salida vacía inesperada: %q", resultText(res))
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
	out := resultText(res)
	for _, want := range []string{"Ventas", "01/05", "09/05", "clics en enlace", "Del 07/05 al 09/05", "subió", "100%"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en la salida:\n%s", want, out)
		}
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
	if !strings.Contains(resultText(res), "Pocos días con clics") {
		t.Errorf("debe avisar que no hay referencia: %q", resultText(res))
	}
}

func TestDailyTrendHandler_WarnsWhenTruncated(t *testing.T) {
	out := formatDailyTrend(app.DailyTrend{
		Level: domain.LevelAdInsights, Truncated: true,
		Entities: []app.EntityTrend{{EntityID: "a1", EntityName: "Piluso"}},
	})
	if !strings.Contains(out, "incompleta") {
		t.Errorf("debe avisar que la serie está incompleta: %q", out)
	}
}

func TestAdSetPerformance_ExplainsMissingConfigForSingleAdSet(t *testing.T) {
	out := formatAdSetPerformance(app.AdSetPerformance{Reports: []app.AdSetReport{
		{Insight: domain.AdSetInsight{AdSetID: "viejo", AdSetName: "Archivado"}},
	}})
	if !strings.Contains(out, "puede estar archivado") {
		t.Errorf("debe explicar por qué no hay fase de aprendizaje: %q", out)
	}
}
