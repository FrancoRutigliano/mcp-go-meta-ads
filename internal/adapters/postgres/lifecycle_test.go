package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

type allowAll struct{}

func (allowAll) Verify(context.Context, registryapp.ApprovalRequest) (string, error) {
	return "franco", nil
}

// TestFullLifecycleOnPostgres es el criterio del paso 5 contra la base real:
// proposed → approved → executed → measured, con una lección creada.
func TestFullLifecycleOnPostgres(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	now := time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC)
	loc, _ := time.LoadLocation("America/Argentina/Buenos_Aires")
	svc := registryapp.New(s, allowAll{}, loc, func() time.Time { return now })

	rec, _, err := svc.LogRecommendation(ctx, registry.NewRecommendationInput{
		TargetType: registry.TargetAd, TargetID: "ad1", Type: registry.TypeCopyChange, Variable: registry.VariableCopy,
		MainValue: `{"primary_text":"texto"}`, Hypothesis: "h", ExpectedEffect: "CTR +20 %", Baseline: registry.Metrics{"ctr": 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveRecommendation(ctx, rec.ID, "franco", "ok"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetDailyCap(ctx, domain.MoneyFromPesos(1000), "franco", "ok"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClaimExecution(ctx, rec.ID, "2026-12-12", domain.Money{}); err != nil {
		t.Fatal(err)
	}
	o, err := svc.LogOutcome(ctx, rec.ID, registry.OutcomeInput{WindowDays: 7, MetricsAfter: registry.Metrics{"ctr": 0.8}, PrimaryMetric: "ctr"})
	if err != nil || o.Verdict != registry.VerdictWorse {
		t.Fatalf("medir: %+v %v", o, err)
	}
	if _, err := svc.UpsertLearning(ctx, registryapp.UpsertLearningInput{Variable: registry.VariableCopy,
		Statement: "Ese texto baja el CTR", EvidenceIDs: []int64{rec.ID}, EffectPct: o.DeltaPct["ctr"], Confidence: o.Confidence}); err != nil {
		t.Fatal(err)
	}

	got, _ := s.GetRecommendation(ctx, rec.ID)
	if got.Status != registry.StatusMeasured {
		t.Errorf("estado final = %s", got.Status)
	}
	// La misma idea, de nuevo, viene con advertencia.
	_, warn, _ := svc.LogRecommendation(ctx, registry.NewRecommendationInput{
		TargetType: registry.TargetAd, TargetID: "ad1", Type: registry.TypeCopyChange, Variable: registry.VariableCopy,
		MainValue: `{"primary_text":" TEXTO "}`, Hypothesis: "h", ExpectedEffect: "e", Baseline: registry.Metrics{"ctr": 1},
	})
	if warn != registryapp.WarnRepeatedFailedFingerprint {
		t.Errorf("advertencia = %q", warn)
	}
	if l, _ := svc.GetLearnings(ctx, registry.VariableCopy, 0); len(l) != 1 {
		t.Errorf("lecciones = %d", len(l))
	}
}

func TestSpendRolloverOnPostgres(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	loc, _ := time.LoadLocation("America/Argentina/Buenos_Aires")
	day1 := time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC)
	svc := registryapp.New(s, allowAll{}, loc, func() time.Time { return day1 })
	if _, err := svc.SetDailyCap(ctx, domain.MoneyFromPesos(9000), "franco", "ok"); err != nil {
		t.Fatal(err)
	}

	day2 := registryapp.New(s, allowAll{}, loc, func() time.Time { return day1.Add(24 * time.Hour) })
	g, found, err := day2.PeekSpendGuard(ctx)

	if err != nil || !found || g.Date != "2026-12-13" || g.DailyCap != domain.MoneyFromPesos(9000) {
		t.Fatalf("arrastre: %+v %v %v", g, found, err)
	}
}
