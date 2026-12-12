package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func juneRange() *domain.DateRange {
	return &domain.DateRange{
		Since: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
		Until: time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC),
	}
}

func TestGetInsights_EvaluatesByCampaignObjective(t *testing.T) {
	fake := &fakeReader{
		campaigns: []domain.Campaign{
			{ID: "1", Objective: "OUTCOME_TRAFFIC"},
			{ID: "2", Objective: "OUTCOME_SALES"},
		},
		insights: []domain.Insight{
			{CampaignID: "1", Metrics: domain.Metrics{Impressions: 40000, LinkClicks: 600}},
			{CampaignID: "2", Metrics: domain.Metrics{Impressions: 40000, LinkClicks: 600}},
		},
	}
	uc := NewGetInsights(fake, defThresholds(), defSufficiency())

	out, _, err := uc.Execute(context.Background(), "", juneRange())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if out[0].Eval.Objective != domain.ObjectiveTraffic || out[0].Eval.ROAS != domain.StatusNotApplicable {
		t.Errorf("campaña de tráfico mal evaluada: %+v", out[0].Eval)
	}
	if out[1].Eval.Objective != domain.ObjectiveSales || out[1].Eval.ROAS != domain.StatusNoData {
		t.Errorf("campaña de ventas mal evaluada: %+v", out[1].Eval)
	}
	if fake.gotCampaignQ.Limit != objectiveLookupLimit {
		t.Errorf("Limit = %d, want %d", fake.gotCampaignQ.Limit, objectiveLookupLimit)
	}
}

// Si no se pueden leer los objetivos, el rendimiento se devuelve igual,
// evaluado por ventas como antes.
func TestGetInsights_ObjectiveLookupFailureFallsBackToSales(t *testing.T) {
	fake := &fakeReader{
		campaignsErr: domain.NewError(domain.KindUpstream, "meta.ListCampaigns", errors.New("boom")),
		insights:     []domain.Insight{{CampaignID: "1"}},
	}
	uc := NewGetInsights(fake, defThresholds(), defSufficiency())

	out, _, err := uc.Execute(context.Background(), "", juneRange())
	if err != nil {
		t.Fatalf("la falla al leer objetivos no debe cortar el reporte: %v", err)
	}
	if out[0].Eval.Objective != domain.ObjectiveUnknown || !out[0].Eval.Objective.SeeksSales() {
		t.Errorf("debería caer a la evaluación por ventas, got %+v", out[0].Eval)
	}
}

func TestGetAdSetPerformance_EvaluatesByCampaignObjective(t *testing.T) {
	fake := &fakeReader{
		campaigns: []domain.Campaign{{ID: "c1", Objective: "OUTCOME_AWARENESS"}},
		adSetIns: []domain.AdSetInsight{
			{AdSetID: "s1", CampaignID: "c1", Metrics: domain.Metrics{Spend: 1000, Impressions: 50000}},
		},
	}
	uc := NewGetAdSetPerformance(fake, defThresholds(), defSufficiency())

	perf, err := uc.Execute(context.Background(), "", juneRange())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	e := perf.Reports[0].Eval
	if e.Objective != domain.ObjectiveAwareness || e.Insufficient || e.CPM == nil {
		t.Errorf("conjunto de reconocimiento mal evaluado: %+v", e)
	}
}

// Con una campaña puntual se lee sólo esa campaña, no la cuenta entera.
func TestObjectivesFor_SingleCampaignReadsOnlyThatCampaign(t *testing.T) {
	fake := &fakeReader{campaign: domain.Campaign{ID: "c1", Objective: "OUTCOME_TRAFFIC"}}

	got := objectivesFor(context.Background(), fake, "c1", "test")

	if got["c1"] != domain.ObjectiveTraffic {
		t.Errorf("objetivo = %q, want trafico", got["c1"])
	}
	if fake.gotCampaignQ.Limit != 0 {
		t.Error("no debería listar todas las campañas para una sola")
	}
}

// Un conjunto de tráfico con ROAS alto no debe ganarle a uno de ventas: su ROAS
// "no aplica" y no puede usarse para ordenar.
func TestGetAdSetPerformance_NonSalesROASDoesNotRank(t *testing.T) {
	fake := &fakeReader{
		campaigns: []domain.Campaign{
			{ID: "ventas", Objective: "OUTCOME_SALES"},
			{ID: "trafico", Objective: "OUTCOME_TRAFFIC"},
		},
		adSetIns: []domain.AdSetInsight{
			{AdSetID: "t", CampaignID: "trafico", Metrics: domain.Metrics{Spend: 100, ROAS: ptrF(9)}},
			{AdSetID: "v", CampaignID: "ventas", Metrics: domain.Metrics{Spend: 10, ROAS: ptrF(1)}},
		},
	}
	uc := NewGetAdSetPerformance(fake, defThresholds(), defSufficiency())

	perf, err := uc.Execute(context.Background(), "", juneRange())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if perf.Reports[0].Insight.AdSetID != "v" {
		t.Errorf("el conjunto de ventas debe ir primero, got %q", perf.Reports[0].Insight.AdSetID)
	}
}

func TestGetAdPerformance_EvaluatesByCampaignObjective(t *testing.T) {
	fake := &fakeReader{
		campaigns: []domain.Campaign{
			{ID: "ventas", Objective: "OUTCOME_SALES"},
			{ID: "trafico", Objective: "OUTCOME_TRAFFIC"},
		},
		ads: []domain.AdInsight{
			{AdID: "t", CampaignID: "trafico", Metrics: domain.Metrics{Spend: 100, ROAS: ptrF(9)}},
			{AdID: "v", CampaignID: "ventas", Metrics: domain.Metrics{Spend: 10, ROAS: ptrF(1)}},
		},
	}
	uc := NewGetAdPerformance(fake, defThresholds(), defSufficiency())

	reports, _, err := uc.Execute(context.Background(), "", juneRange(), 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reports[0].Ad.AdID != "v" {
		t.Errorf("el anuncio de ventas debe ir primero, got %q", reports[0].Ad.AdID)
	}
	if reports[1].Eval.ROAS != domain.StatusNotApplicable {
		t.Errorf("anuncio de tráfico: ROAS = %q, want no_aplica", reports[1].Eval.ROAS)
	}
}

func TestGetAudienceBreakdown_UsesCampaignObjective(t *testing.T) {
	fake := &fakeReader{
		campaign:  domain.Campaign{ID: "c1", Objective: "OUTCOME_AWARENESS"},
		breakdown: domain.AudienceBreakdown{Segments: []domain.AudienceSegment{{Label: "18-24", Metrics: domain.Metrics{Impressions: 5000}}}},
	}
	uc := NewGetAudienceBreakdown(fake, defThresholds(), defSufficiency())

	br, _, err := uc.Execute(context.Background(), "c1", domain.DimensionAge, juneRange())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if br.Segments[0].Eval.Objective != domain.ObjectiveAwareness {
		t.Errorf("Objective = %q, want reconocimiento", br.Segments[0].Eval.Objective)
	}
}

// Sin campaña, el desglose mezcla campañas de distinto objetivo: se evalúa por
// ventas como antes y no se gasta una llamada en leer objetivos.
func TestGetAudienceBreakdown_AccountLevelSkipsLookup(t *testing.T) {
	fake := &fakeReader{breakdown: domain.AudienceBreakdown{Segments: []domain.AudienceSegment{{Label: "x"}}}}
	uc := NewGetAudienceBreakdown(fake, defThresholds(), defSufficiency())

	br, _, err := uc.Execute(context.Background(), "", domain.DimensionAge, juneRange())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !br.Segments[0].Eval.Objective.SeeksSales() || fake.gotCampaignQ.Limit != 0 {
		t.Errorf("a nivel cuenta debe evaluar por ventas sin leer campañas, got %+v", br.Segments[0].Eval)
	}
}
