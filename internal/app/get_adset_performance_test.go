package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func mayRange() *domain.DateRange {
	return &domain.DateRange{
		Since: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		Until: time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC),
	}
}

func TestGetAdSetPerformance_JoinsLearningAndSortsWinnersFirst(t *testing.T) {
	fake := &fakeReader{
		adSetIns: []domain.AdSetInsight{
			{AdSetID: "flojo", Metrics: domain.Metrics{Spend: 500, Purchases: ptrI(5), ROAS: ptrF(1.2)}},
			{AdSetID: "sin-roas", Metrics: domain.Metrics{Spend: 900}},
			{AdSetID: "ganador", Metrics: domain.Metrics{Spend: 100, Purchases: ptrI(8), ROAS: ptrF(5)}},
		},
		listedAdSets: []domain.AdSet{
			{ID: "ganador", Learning: domain.LearningInfo{Status: domain.LearningSuccess}},
			{ID: "flojo", Learning: domain.LearningInfo{Status: domain.LearningInProgress}},
		},
	}
	uc := NewGetAdSetPerformance(fake, defThresholds(), defSufficiency())

	res, err := uc.Execute(context.Background(), "c1", mayRange())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if fake.gotAdSetInsQ.CampaignID != "c1" || fake.gotAdSetQ.CampaignID != "c1" {
		t.Errorf("las dos lecturas deben filtrar por la campaña: %+v %+v", fake.gotAdSetInsQ, fake.gotAdSetQ)
	}
	got := []string{res.Reports[0].Insight.AdSetID, res.Reports[1].Insight.AdSetID, res.Reports[2].Insight.AdSetID}
	if got[0] != "ganador" || got[1] != "flojo" || got[2] != "sin-roas" {
		t.Errorf("orden = %v, esperaba ganador, flojo, sin-roas", got)
	}
	if res.Reports[1].AdSet == nil || !res.Reports[1].AdSet.ConclusionsArePreliminary() {
		t.Error("el conjunto en aprendizaje debe traer su fase y marcarse como preliminar")
	}
	if res.Reports[2].AdSet != nil {
		t.Error("un conjunto sin configuración leída debe quedar sin AdSet, no con uno vacío inventado")
	}
	if res.ConfigUnavailable {
		t.Error("la configuración se leyó bien")
	}
}

func TestGetAdSetPerformance_ConfigFailureDoesNotHidePerformance(t *testing.T) {
	// learning_stage_info no está disponible en todas las cuentas: si esa lectura
	// falla, el rendimiento se muestra igual y se avisa que falta la fase.
	fake := &fakeReader{
		adSetIns: []domain.AdSetInsight{{AdSetID: "as1", Metrics: domain.Metrics{Spend: 100}}},
		listErr:  domain.NewError(domain.KindUpstream, "meta.ListAdSets", errors.New("campo no disponible")),
	}
	uc := NewGetAdSetPerformance(fake, defThresholds(), defSufficiency())

	res, err := uc.Execute(context.Background(), "", mayRange())
	if err != nil {
		t.Fatalf("no debe fallar por la configuración: %v", err)
	}
	if !res.ConfigUnavailable || len(res.Reports) != 1 {
		t.Errorf("esperaba rendimiento con aviso de configuración faltante: %+v", res)
	}
}

func TestGetAdSetPerformance_PerformanceErrorPropagates(t *testing.T) {
	fake := &fakeReader{err: domain.NewError(domain.KindUnauthorized, "meta", errors.New("token"))}
	uc := NewGetAdSetPerformance(fake, defThresholds(), defSufficiency())

	_, err := uc.Execute(context.Background(), "", mayRange())
	if domain.KindOf(err) != domain.KindUnauthorized {
		t.Errorf("Kind = %v, esperaba unauthorized", domain.KindOf(err))
	}
}

func TestGetAdSetPerformance_DefaultRangeAndInvalidRange(t *testing.T) {
	fake := &fakeReader{}
	now := time.Date(2026, 6, 15, 13, 0, 0, 0, time.UTC)
	uc := NewGetAdSetPerformanceWithClock(fake, defThresholds(), defSufficiency(), fixedClock(now))

	res, err := uc.Execute(context.Background(), "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Range.Days() != defaultInsightDays+1 {
		t.Errorf("rango por defecto = %d días", res.Range.Days())
	}

	_, err = uc.Execute(context.Background(), "", &domain.DateRange{Since: now, Until: now.AddDate(0, 0, -1)})
	if domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("rango invertido debe ser invalid_input, got %v", err)
	}
}
