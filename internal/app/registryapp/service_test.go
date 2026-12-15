package registryapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/memregistry"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

type allowAll struct{ got []ApprovalRequest }

func (a *allowAll) Verify(_ context.Context, r ApprovalRequest) (string, error) {
	a.got = append(a.got, r)
	return "franco (verificado)", nil
}

type emptyIdentity struct{}

func (emptyIdentity) Verify(context.Context, ApprovalRequest) (string, error) { return "", nil }

var now = time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC) // 12/12 12:00 en Argentina

func newService(t *testing.T, v ApprovalVerifier) (*Service, *memregistry.Store) {
	t.Helper()
	loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	if err != nil {
		t.Fatal(err)
	}
	store := memregistry.New()
	return New(store, v, loc, func() time.Time { return now }), store
}

func input() registry.NewRecommendationInput {
	return registry.NewRecommendationInput{
		TargetType: registry.TargetAd, TargetID: "ad1", Type: registry.TypeCopyChange,
		Variable: registry.VariableCopy, MainValue: `{"primary_text":"texto"}`, Hypothesis: "h", ExpectedEffect: "CTR +20 %",
		Baseline: registry.Metrics{"ctr": 1},
	}
}

func TestFullLifecycleCreatesLearning(t *testing.T) {
	s, store := newService(t, &allowAll{})
	ctx := context.Background()

	rec, warn, err := s.LogRecommendation(ctx, input())
	if err != nil || warn != "" || rec.ID == 0 {
		t.Fatalf("registrar: %v %q", err, warn)
	}
	if _, err := s.ApproveRecommendation(ctx, rec.ID, "franco", "prueba"); err != nil {
		t.Fatalf("aprobar: %v", err)
	}
	// La ejecución la hace confirm_action a través de los frenos; acá se simula
	// la reserva con el store.
	if _, err := s.SetDailyCap(ctx, domain.MoneyFromPesos(1000), "franco", "ok"); err != nil {
		t.Fatal(err)
	}
	if err := store.ClaimExecution(ctx, rec.ID, "2026-12-12", domain.Money{}); err != nil {
		t.Fatal(err)
	}

	out, err := s.LogOutcome(ctx, rec.ID, registry.OutcomeInput{WindowDays: 7, MetricsAfter: registry.Metrics{"ctr": 1.4}, PrimaryMetric: "ctr"})
	if err != nil || out.Verdict != registry.VerdictImproved {
		t.Fatalf("medir: %+v %v", out, err)
	}
	measured, _ := store.GetRecommendation(ctx, rec.ID)
	if measured.Status != registry.StatusMeasured {
		t.Errorf("estado tras medir = %s", measured.Status)
	}

	l, err := s.UpsertLearning(ctx, UpsertLearningInput{Variable: registry.VariableCopy, Statement: "El gancho de playa sube el CTR",
		EvidenceIDs: []int64{rec.ID}, EffectPct: out.DeltaPct["ctr"], Confidence: out.Confidence})
	if err != nil || l.ID == 0 || l.EffectPctAvg != 40 {
		t.Fatalf("lección: %+v %v", l, err)
	}
	list, _ := s.GetLearnings(ctx, registry.VariableCopy, 0)
	if len(list) != 1 {
		t.Errorf("lecciones: %d", len(list))
	}
}

func TestLogRecommendationWarnsOnRepeatedFailedFingerprint(t *testing.T) {
	s, store := newService(t, &allowAll{})
	ctx := context.Background()
	first, _, _ := s.LogRecommendation(ctx, input())
	store.AddOutcomeForTest(registry.Outcome{RecommendationID: first.ID, Verdict: registry.VerdictWorse})

	again, warn, err := s.LogRecommendation(ctx, input())

	if err != nil || warn != WarnRepeatedFailedFingerprint || again.ID == first.ID {
		t.Fatalf("repetida: %v %q", err, warn)
	}
}

func TestLogRecommendationRejectsInvalidInput(t *testing.T) {
	s, _ := newService(t, &allowAll{})
	in := input()
	in.Hypothesis = ""

	if _, _, err := s.LogRecommendation(context.Background(), in); !errors.Is(err, registry.ErrInvalidRecommendation) {
		t.Fatalf("error = %v", err)
	}
}

func TestApprovalFailsClosedWithDenyAll(t *testing.T) {
	s, store := newService(t, DenyAll{})
	ctx := context.Background()
	rec, _, _ := s.LogRecommendation(ctx, input())

	_, err := s.ApproveRecommendation(ctx, rec.ID, "franco", "")

	if !errors.Is(err, ErrApprovalUnverified) {
		t.Fatalf("error = %v", err)
	}
	got, _ := store.GetRecommendation(ctx, rec.ID)
	if got.Status != registry.StatusProposed {
		t.Errorf("no debe aprobarse: %s", got.Status)
	}
	if _, err := s.SetDailyCap(ctx, domain.MoneyFromPesos(10000), "franco", ""); !errors.Is(err, ErrApprovalUnverified) {
		t.Errorf("tope sin verificar: %v", err)
	}
}

func TestApprovalPassesTheRequestToTheVerifier(t *testing.T) {
	v := &allowAll{}
	s, _ := newService(t, v)
	rec, _, _ := s.LogRecommendation(context.Background(), input())

	_, _ = s.ApproveRecommendation(context.Background(), rec.ID, "franco", "123456")

	if len(v.got) != 1 || v.got[0].Action != ActionApproveRecommendation || v.got[0].SubjectID != rec.ID || v.got[0].Proof != "123456" {
		t.Errorf("pedido al verificador: %+v", v.got)
	}
}

func TestApprovalStoresVerifiedIdentity(t *testing.T) {
	s, store := newService(t, &allowAll{})
	rec, _, _ := s.LogRecommendation(context.Background(), input())

	_, _ = s.ApproveRecommendation(context.Background(), rec.ID, "cualquiera", "x")

	got, _ := store.GetRecommendation(context.Background(), rec.ID)
	if got.ApprovedBy != "franco (verificado)" {
		t.Errorf("approved_by = %q: tiene que ser la identidad del verificador", got.ApprovedBy)
	}
}

func TestApprovalRejectsEmptyIdentity(t *testing.T) {
	s, _ := newService(t, emptyIdentity{})
	rec, _, _ := s.LogRecommendation(context.Background(), input())

	if _, err := s.ApproveRecommendation(context.Background(), rec.ID, "franco", "x"); !errors.Is(err, ErrApprovalUnverified) {
		t.Fatalf("error = %v", err)
	}
}

func TestRejectRecommendation(t *testing.T) {
	s, _ := newService(t, DenyAll{})
	rec, _, _ := s.LogRecommendation(context.Background(), input())

	got, err := s.RejectRecommendation(context.Background(), rec.ID, "no convence")

	if err != nil || got.Status != registry.StatusRejected {
		t.Fatalf("rechazar (no necesita verificación): %+v %v", got, err)
	}
	if _, err := s.RejectRecommendation(context.Background(), 999, "x"); domain.KindOf(err) != domain.KindNotFound {
		t.Errorf("inexistente: %v", err)
	}
}

func TestListRecommendations(t *testing.T) {
	s, _ := newService(t, &allowAll{})
	_, _, _ = s.LogRecommendation(context.Background(), input())

	list, err := s.ListRecommendations(context.Background(), RecommendationQuery{Status: registry.StatusProposed, Since: "2026-12-12"})

	if err != nil || len(list) != 1 {
		t.Fatalf("lista: %d %v", len(list), err)
	}
	if later, _ := s.ListRecommendations(context.Background(), RecommendationQuery{Since: "2026-12-13"}); len(later) != 0 {
		t.Errorf("desde mañana: %d", len(later))
	}
	if _, err := s.ListRecommendations(context.Background(), RecommendationQuery{Since: "12/12/2026"}); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("fecha mal escrita: %v", err)
	}
}

func TestUpsertLearningAddsEvidence(t *testing.T) {
	s, _ := newService(t, &allowAll{})
	ctx := context.Background()
	l, _ := s.UpsertLearning(ctx, UpsertLearningInput{Variable: registry.VariableAudience, Statement: "x", EvidenceIDs: []int64{1}, EffectPct: 20, Confidence: 0.5})

	updated, err := s.UpsertLearning(ctx, UpsertLearningInput{ID: l.ID, EvidenceIDs: []int64{2}, EffectPct: 10, Confidence: 0.6})

	if err != nil || updated.NTests != 2 || updated.EffectPctAvg != 15 {
		t.Fatalf("sumar evidencia: %+v %v", updated, err)
	}
	if _, err := s.UpsertLearning(ctx, UpsertLearningInput{ID: 999, EvidenceIDs: []int64{3}, Confidence: 0.5}); domain.KindOf(err) != domain.KindNotFound {
		t.Errorf("inexistente: %v", err)
	}
}

func TestSetAdState(t *testing.T) {
	s, _ := newService(t, &allowAll{})
	ctx := context.Background()

	if _, err := s.SetAdState(ctx, "ad1", registry.AdLearning, "nuevo"); err != nil {
		t.Fatal(err)
	}
	got, err := s.SetAdState(ctx, "ad1", registry.AdWinner, "CPA bajo")
	if err != nil || got.State != registry.AdWinner {
		t.Fatalf("cambiar: %+v %v", got, err)
	}
	if _, err := s.SetAdState(ctx, "ad1", registry.AdWinner, "otra vez"); !errors.Is(err, registry.ErrInvalidAdState) {
		t.Errorf("mismo estado: %v", err)
	}
	states, _ := s.GetAdStates(ctx)
	if len(states) != 1 {
		t.Errorf("estados: %d", len(states))
	}
}

func TestSpendGuardPeekAndRollover(t *testing.T) {
	s, store := newService(t, &allowAll{})
	ctx := context.Background()

	if g, found, err := s.PeekSpendGuard(ctx); err != nil || found || g.Date != "2026-12-12" {
		t.Fatalf("sin tope: %+v %v %v", g, found, err)
	}
	g, err := s.SetDailyCap(ctx, domain.MoneyFromPesos(12000), "franco", "ok")
	if err != nil || g.Date != "2026-12-12" || g.DailyCap != domain.MoneyFromPesos(12000) {
		t.Fatalf("fijar tope: %+v %v", g, err)
	}
	_ = store.SetBrake(ctx, "2026-12-12", true, "gasto sin ventas")

	tomorrow := s.withClock(func() time.Time { return now.Add(24 * time.Hour) })
	next, found, err := tomorrow.PeekSpendGuard(ctx)
	if err != nil || !found || next.Date != "2026-12-13" || next.SpentToday.Cents != 0 || !next.BrakeTriggered || next.DailyCap != domain.MoneyFromPesos(12000) {
		t.Fatalf("día siguiente: %+v %v %v", next, found, err)
	}
	if _, ok, _ := store.GetSpendGuard(ctx, "2026-12-13"); ok {
		t.Error("mirar el tope no debe escribir en la base")
	}

	// Cambiar el tope al día siguiente conserva el freno heredado.
	capped, err := tomorrow.SetDailyCap(ctx, domain.MoneyFromPesos(8000), "franco", "ok")
	if err != nil || !capped.BrakeTriggered || capped.DailyCap != domain.MoneyFromPesos(8000) {
		t.Errorf("tope nuevo: %+v %v", capped, err)
	}
}

func TestSetDailyCapRejectsZero(t *testing.T) {
	s, _ := newService(t, &allowAll{})

	if _, err := s.SetDailyCap(context.Background(), domain.Money{}, "franco", "ok"); !errors.Is(err, registry.ErrInvalidCap) {
		t.Fatalf("error = %v", err)
	}
}

func TestApprovalChecksStateBeforeSpendingTheCode(t *testing.T) {
	// Un código de 6 dígitos sirve una sola vez: no se gasta en una
	// recomendación que ya no se puede aprobar.
	v := &allowAll{}
	s, _ := newService(t, v)
	rec, _, _ := s.LogRecommendation(context.Background(), input())
	if _, err := s.RejectRecommendation(context.Background(), rec.ID, "no"); err != nil {
		t.Fatal(err)
	}

	_, err := s.ApproveRecommendation(context.Background(), rec.ID, "franco", "123456")

	if err == nil || len(v.got) != 0 {
		t.Errorf("error %v, pedidos al verificador %d: tenía que rechazarse sin verificar", err, len(v.got))
	}
	if _, err := s.ApproveRecommendation(context.Background(), 999, "franco", "123456"); domain.KindOf(err) != domain.KindNotFound || len(v.got) != 0 {
		t.Errorf("inexistente: %v, pedidos %d", err, len(v.got))
	}
}
