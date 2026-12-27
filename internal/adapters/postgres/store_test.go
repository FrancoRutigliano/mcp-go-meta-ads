package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

func migratedStore(t *testing.T) *Store {
	t.Helper()
	s := migratedStoreNoQuota(t)
	// Como el servidor al arrancar: cupos de sobra, que cada test ajusta.
	if _, err := s.SeedMailQuotaSettings(context.Background(), roomyQuota()); err != nil {
		t.Fatal(err)
	}
	return s
}

// migratedStoreNoQuota es la base recién migrada, sin cupos de mails.
func migratedStoreNoQuota(t *testing.T) *Store {
	t.Helper()
	db := testDB(t)
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return NewStore(db)
}

func sampleRec(t *testing.T) registry.Recommendation {
	t.Helper()
	cost := domain.MoneyFromPesos(1500.5)
	r, err := registry.NewRecommendation(registry.NewRecommendationInput{
		TargetType: registry.TargetAdSet, TargetID: "as1", Type: registry.TypeBudgetUp,
		Variable: registry.VariableBudget, MainValue: "12000", Hypothesis: "h", ExpectedEffect: "CPA -10 %",
		Baseline: registry.Metrics{"cpa": 9000.5, "ctr": 1.2}, CostEstimate: &cost,
	}, time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRecommendationRoundTripAndLifecycle(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()

	created, err := s.CreateRecommendation(ctx, sampleRec(t))
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 || created.CostEstimate == nil || created.CostEstimate.Cents != 150050 || created.Baseline["cpa"] != 9000.5 || created.MainValue != "12000.00" {
		t.Fatalf("ida y vuelta: %+v", created)
	}

	approved, _ := created.Approve("franco", time.Now())
	if err := s.UpdateRecommendationStatus(ctx, approved, registry.StatusProposed); err != nil {
		t.Fatal(err)
	}
	// Una segunda aprobación concurrente ya no encuentra el estado proposed.
	if err := s.UpdateRecommendationStatus(ctx, approved, registry.StatusProposed); !errors.Is(err, registry.ErrConflict) {
		t.Errorf("doble actualización: %v", err)
	}
	got, err := s.GetRecommendation(ctx, created.ID)
	if err != nil || got.Status != registry.StatusApproved || got.ApprovedBy != "franco" || got.ApprovedAt == nil {
		t.Errorf("leída: %+v %v", got, err)
	}

	if _, err := s.GetRecommendation(ctx, 9999); domain.KindOf(err) != domain.KindNotFound {
		t.Errorf("inexistente: %v", err)
	}
}

func TestListRecommendationsFilters(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	a, _ := s.CreateRecommendation(ctx, sampleRec(t))
	b := sampleRec(t)
	b.TargetID = "as2"
	_, _ = s.CreateRecommendation(ctx, b)

	all, err := s.ListRecommendations(ctx, ports.RecommendationFilter{})
	if err != nil || len(all) != 2 || all[0].TargetID != "as2" {
		t.Fatalf("todas: %d %v", len(all), err)
	}
	dec1 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	only, _ := s.ListRecommendations(ctx, ports.RecommendationFilter{TargetID: "as1", Status: registry.StatusProposed, Variable: registry.VariableBudget, Since: &dec1})
	if len(only) != 1 || only[0].ID != a.ID {
		t.Errorf("filtradas: %+v", only)
	}
	jan := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	none, _ := s.ListRecommendations(ctx, ports.RecommendationFilter{Since: &jan})
	if len(none) != 0 {
		t.Errorf("desde 2027: %d", len(none))
	}
}

func TestFailedFingerprintAndOutcomes(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	rec := approvedRec(t, s)

	if failed, err := s.HasFailedFingerprint(ctx, rec.Fingerprint); err != nil || failed {
		t.Fatalf("sin medir: %v %v", failed, err)
	}
	out := registry.Outcome{RecommendationID: rec.ID, MeasuredAt: time.Now(), WindowDays: 7,
		MetricsAfter: registry.Metrics{"cpa": 9500}, DeltaPct: registry.Metrics{"cpa": 5.55}, Verdict: registry.VerdictSame, Confidence: 0.5}
	if _, err := s.RecordOutcome(ctx, out); !errors.Is(err, registry.ErrConflict) {
		t.Fatalf("medir sin ejecutar: %v", err)
	}
	if err := s.ClaimExecution(ctx, rec.ID, "2026-12-12", domain.Money{}); err != nil {
		t.Fatal(err)
	}
	o, err := s.RecordOutcome(ctx, out)
	if err != nil || o.ID == 0 {
		t.Fatalf("medición: %v", err)
	}
	if got, _ := s.GetRecommendation(ctx, rec.ID); got.Status != registry.StatusMeasured {
		t.Errorf("estado = %s", got.Status)
	}
	if _, err := s.RecordOutcome(ctx, out); !errors.Is(err, registry.ErrConflict) {
		t.Errorf("medir dos veces: %v", err)
	}
	if failed, _ := s.HasFailedFingerprint(ctx, rec.Fingerprint); !failed {
		t.Error("una idea medida como same cuenta como fallida")
	}
}

// approvedRec crea una recomendación aprobada y un tope de 15000 para el 12/12.
func approvedRec(t *testing.T, s *Store) registry.Recommendation {
	t.Helper()
	ctx := context.Background()
	rec, err := s.CreateRecommendation(ctx, sampleRec(t))
	if err != nil {
		t.Fatal(err)
	}
	approved, _ := rec.Approve("franco", time.Now())
	if err := s.UpdateRecommendationStatus(ctx, approved, registry.StatusProposed); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetDailyCap(ctx, "2026-12-12", domain.MoneyFromPesos(15000)); err != nil {
		t.Fatal(err)
	}
	return approved
}

func TestClaimExecutionIsAtomic(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	rec := approvedRec(t, s)

	if err := s.ClaimExecution(ctx, rec.ID, "2026-12-12", domain.MoneyFromPesos(20000)); !errors.Is(err, registry.ErrDailyCapExceeded) {
		t.Fatalf("supera el tope: %v", err)
	}
	if got, _ := s.GetRecommendation(ctx, rec.ID); got.Status != registry.StatusApproved {
		t.Fatalf("un rechazo deshace todo: quedó %s", got.Status)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.ClaimExecution(ctx, rec.ID, "2026-12-12", domain.MoneyFromPesos(1000)); err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	g, _, _ := s.GetSpendGuard(ctx, "2026-12-12")
	if wins != 1 || g.SpentToday != domain.MoneyFromPesos(1000) {
		t.Fatalf("ganaron %d, gasto %v: tiene que ser 1 y 1000", wins, g.SpentToday.Pesos())
	}

	if err := s.ReleaseExecution(ctx, rec.ID, "2026-12-12", domain.MoneyFromPesos(1000)); err != nil {
		t.Fatal(err)
	}
	g, _, _ = s.GetSpendGuard(ctx, "2026-12-12")
	got, _ := s.GetRecommendation(ctx, rec.ID)
	if g.SpentToday.Cents != 0 || got.Status != registry.StatusFailed {
		t.Errorf("tras liberar: gasto %v, estado %s", g.SpentToday.Pesos(), got.Status)
	}
	if err := s.ReleaseExecution(ctx, rec.ID, "2026-12-12", domain.Money{}); !errors.Is(err, registry.ErrConflict) {
		t.Errorf("liberar dos veces: %v", err)
	}
}

func TestClaimExecutionRespectsBrakeAndMissingCap(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	rec := approvedRec(t, s)

	if err := s.ClaimExecution(ctx, rec.ID, "2026-12-20", domain.Money{}); !errors.Is(err, registry.ErrDailyCapMissing) {
		t.Errorf("día sin fila: %v", err)
	}
	if err := s.SetBrake(ctx, "2026-12-12", true, "gasto sin ventas"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClaimExecution(ctx, rec.ID, "2026-12-12", domain.Money{}); !errors.Is(err, registry.ErrBrakeActive) {
		t.Errorf("freno: %v", err)
	}
	if err := s.SetBrake(ctx, "2030-01-01", true, "x"); domain.KindOf(err) != domain.KindNotFound {
		t.Errorf("freno en día sin fila: %v", err)
	}
}

func TestExecutionsAndSpendGuard(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	rec, _ := s.CreateRecommendation(ctx, sampleRec(t))

	params, _ := json.Marshal(map[string]string{"proposal_id": "p1"})
	if err := s.LogExecution(ctx, registry.Execution{RecommendationID: &rec.ID, ExecutedAt: time.Now(), Tool: "confirm_action", Params: params}); err != nil {
		t.Fatal(err)
	}
	if err := s.LogExecution(ctx, registry.Execution{ExecutedAt: time.Now(), Tool: "confirm_action", Error: "not_approved"}); err != nil {
		t.Fatalf("sin recomendación ni params: %v", err)
	}

	if _, found, err := s.EnsureSpendGuard(ctx, "2026-12-12"); err != nil || found {
		t.Fatalf("sin tope nunca fijado: %v %v", found, err)
	}
	if _, err := s.SetDailyCap(ctx, "2026-12-12", domain.MoneyFromPesos(15000)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBrake(ctx, "2026-12-12", true, "gasto sin ventas"); err != nil {
		t.Fatal(err)
	}

	// El día siguiente hereda tope y freno, con gasto en cero.
	next, found, err := s.EnsureSpendGuard(ctx, "2026-12-14")
	if err != nil || !found || next.DailyCap.Cents != 1500000 || !next.BrakeTriggered || next.SpentToday.Cents != 0 {
		t.Fatalf("arrastre: %+v %v %v", next, found, err)
	}
	// Cambiar el tope no libera el freno.
	capped, err := s.SetDailyCap(ctx, "2026-12-14", domain.MoneyFromPesos(9000))
	if err != nil || !capped.BrakeTriggered || capped.DailyCap.Cents != 900000 {
		t.Errorf("tope nuevo: %+v %v", capped, err)
	}
	if prev, found, _ := s.LatestSpendGuardBefore(ctx, "2026-12-14"); !found || prev.Date != "2026-12-12" {
		t.Errorf("anterior al 14: %+v %v", prev, found)
	}
	if err := s.SetBrake(ctx, "2026-12-14", false, "liberado"); err != nil {
		t.Fatal(err)
	}
	released, _, _ := s.GetSpendGuard(ctx, "2026-12-14")
	if released.BrakeTriggered || released.BrakeReason != "" {
		t.Errorf("liberado: %+v", released)
	}
}

func TestLearningsRoundTrip(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	l, _ := registry.NewLearning(registry.VariableCreative, "Playa rinde más", []int64{1, 2}, 35.5, 0.6, time.Now())

	created, err := s.CreateLearning(ctx, l)
	if err != nil || created.ID == 0 || len(created.EvidenceIDs) != 2 || created.EffectPctAvg != 35.5 {
		t.Fatalf("crear: %+v %v", created, err)
	}
	updated, _ := created.AddEvidence([]int64{3}, -10, 0.4, time.Now())
	if err := s.UpdateLearning(ctx, updated, created.NTests); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateLearning(ctx, updated, created.NTests); !errors.Is(err, registry.ErrConflict) {
		t.Errorf("actualización con versión vieja: %v", err)
	}
	got, err := s.GetLearning(ctx, created.ID)
	if err != nil || got.NTests != 3 || got.Contradictions != 1 || len(got.EvidenceIDs) != 3 {
		t.Errorf("leída: %+v %v", got, err)
	}

	list, _ := s.ListLearnings(ctx, registry.VariableCreative, 0.3)
	if len(list) != 1 {
		t.Errorf("lista: %d", len(list))
	}
	if high, _ := s.ListLearnings(ctx, "", 0.9); len(high) != 0 {
		t.Errorf("confianza mínima 0,9: %d", len(high))
	}
	if _, err := s.GetLearning(ctx, 999); domain.KindOf(err) != domain.KindNotFound {
		t.Errorf("inexistente: %v", err)
	}
	missing := got
	missing.ID = 999
	if err := s.UpdateLearning(ctx, missing, missing.NTests); domain.KindOf(err) != domain.KindNotFound {
		t.Errorf("actualizar inexistente: %v", err)
	}
}

func TestAdStatesWithHistory(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()

	if _, found, err := s.GetAdState(ctx, "ad1"); err != nil || found {
		t.Fatalf("sin estado: %v %v", found, err)
	}
	first, c1, _ := registry.ChangeAdState(nil, "ad1", registry.AdLearning, "nuevo", time.Now())
	if err := s.SaveAdState(ctx, first, c1); err != nil {
		t.Fatal(err)
	}
	next, c2, _ := registry.ChangeAdState(&first, "ad1", registry.AdWinner, "CPA bajo", time.Now())
	if err := s.SaveAdState(ctx, next, c2); err != nil {
		t.Fatal(err)
	}

	got, found, _ := s.GetAdState(ctx, "ad1")
	if !found || got.State != registry.AdWinner {
		t.Errorf("estado: %+v", got)
	}
	// Un cambio calculado sobre un estado viejo no pisa al nuevo.
	if err := s.SaveAdState(ctx, next, c2); !errors.Is(err, registry.ErrConflict) {
		t.Errorf("estado viejo: %v", err)
	}
	if err := s.SaveAdState(ctx, first, c1); !errors.Is(err, registry.ErrConflict) {
		t.Errorf("primer estado repetido: %v", err)
	}
	var history int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM ad_state_history WHERE ad_id = 'ad1'`).Scan(&history); err != nil || history != 2 {
		t.Errorf("historial: %d %v", history, err)
	}
	list, _ := s.ListAdStates(ctx)
	if len(list) != 1 {
		t.Errorf("lista: %d", len(list))
	}
}

func TestConsumeApprovalStepIsSingleUse(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()

	for _, tc := range []struct {
		step int64
		want bool
	}{{100, true}, {100, false}, {99, false}, {101, true}} {
		got, err := s.ConsumeApprovalStep(ctx, tc.step)
		if err != nil || got != tc.want {
			t.Errorf("paso %d: %v %v, quería %v", tc.step, got, err, tc.want)
		}
	}
}

func TestRecordSpendNeverLowers(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	if _, found, err := s.RecordSpend(ctx, "2026-12-12", domain.MoneyFromPesos(1)); err != nil || found {
		t.Fatalf("sin tope: %v %v", found, err)
	}
	_, _ = s.SetDailyCap(ctx, "2026-12-12", domain.MoneyFromPesos(10000))
	if g, _, _ := s.RecordSpend(ctx, "2026-12-12", domain.MoneyFromPesos(3000)); g.SpentToday != domain.MoneyFromPesos(3000) {
		t.Fatalf("gasto %v", g.SpentToday.Pesos())
	}
	if g, _, _ := s.RecordSpend(ctx, "2026-12-12", domain.MoneyFromPesos(1000)); g.SpentToday != domain.MoneyFromPesos(3000) {
		t.Fatalf("no baja: %v", g.SpentToday.Pesos())
	}
}

func TestClaimReductionIgnoresCapButIsSingleUse(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	rec := approvedRec(t, s)
	_ = s.SetBrake(ctx, "2026-12-12", true, "freno")

	if err := s.ClaimReduction(ctx, rec.ID); err != nil {
		t.Fatalf("con freno: %v", err)
	}
	if err := s.ClaimReduction(ctx, rec.ID); !errors.Is(err, registry.ErrAlreadyExecuted) {
		t.Fatalf("dos veces: %v", err)
	}
	if got, _ := s.GetRecommendation(ctx, rec.ID); got.Status != registry.StatusExecuted {
		t.Fatalf("estado %s", got.Status)
	}
}

func TestApprovalFailuresAreCountedAndPruned(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	t0 := time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)

	for _, at := range []time.Time{t0.Add(-72 * time.Hour), t0.Add(-time.Hour), t0} {
		if err := s.RecordApprovalFailure(ctx, at); err != nil {
			t.Fatal(err)
		}
	}

	day, err := s.CountApprovalFailures(ctx, t0.Add(-24*time.Hour))
	if err != nil || day != 2 {
		t.Errorf("fallos del día = %d (%v), quería 2", day, err)
	}
	all, _ := s.CountApprovalFailures(ctx, time.Time{})
	if all != 2 {
		t.Errorf("el fallo de hace 3 días tenía que borrarse: quedan %d", all)
	}
}

// Migración 00005: una recomendación de crear un público actúa sobre la cuenta.
func TestAccountTargetIsStored(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	r, err := registry.NewRecommendation(registry.NewRecommendationInput{
		TargetType: registry.TargetAccount, TargetID: "act_331498724", Type: registry.TypeNewAudience,
		Variable: registry.VariableAudience, MainValue: "Purchasers:180d", Hypothesis: "h", ExpectedEffect: "e",
		Baseline: registry.Metrics{},
	}, time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.CreateRecommendation(ctx, r)
	if err != nil {
		t.Fatalf("la base rechazó target_type account: %v", err)
	}
	got, err := s.GetRecommendation(ctx, saved.ID)
	if err != nil || got.TargetType != registry.TargetAccount || got.MainValue != "purchasers:180d" {
		t.Fatalf("got %+v, err %v", got, err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE recommendations SET target_type = 'otro' WHERE id = $1`, saved.ID); err == nil {
		t.Error("la restricción tiene que seguir rechazando niveles desconocidos")
	}
}

// Un presupuesto se reserva una vez por día, y se libera cuando lo suelta la
// última ejecución que lo sostiene (DECISIONES.md #66).
func TestClaimExecutionHoldsEachBudgetOnce(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	const day = "2026-12-12" // approvedRec fija un tope de 15.000
	six, eight := domain.MoneyFromPesos(6000), domain.MoneyFromPesos(8000)
	adset := domain.BudgetHold{HolderID: "201", Amount: six}
	wantSpent := func(step string, pesos float64) {
		t.Helper()
		if g, _, err := s.GetSpendGuard(ctx, day); err != nil || g.SpentToday != domain.MoneyFromPesos(pesos) {
			t.Fatalf("%s: gasto %v, want %v (%v)", step, g.SpentToday.Pesos(), pesos, err)
		}
	}
	claim := func(step string, holds ...domain.BudgetHold) int64 {
		t.Helper()
		rec := approvedRec(t, s)
		if err := s.ClaimExecution(ctx, rec.ID, day, domain.TotalHeld(holds), holds...); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		return rec.ID
	}
	release := func(id int64) {
		t.Helper()
		// Meta contesta pasada la medianoche: se descuenta del día de la reserva.
		if err := s.ReleaseExecution(ctx, id, "2026-12-13", six); err != nil {
			t.Fatal(err)
		}
	}

	first := claim("conjunto", adset)
	wantSpent("conjunto", 6000)
	second := claim("anuncio en el mismo conjunto", adset)
	wantSpent("anuncio en el mismo conjunto", 6000)

	release(first)
	wantSpent("el anuncio todavía sostiene la reserva", 6000)
	release(second)
	wantSpent("nadie la sostiene", 0)

	claim("de nuevo", adset)
	raised := claim("con el presupuesto subido a 8.000 y otro conjunto de 6.000", domain.BudgetHold{HolderID: "201", Amount: eight},
		domain.BudgetHold{HolderID: "202", Amount: six})
	wantSpent("suma sólo lo nuevo", 14000)

	over := approvedRec(t, s)
	if err := s.ClaimExecution(ctx, over.ID, day, six, domain.BudgetHold{HolderID: "203", Amount: six}); !errors.Is(err, registry.ErrDailyCapExceeded) {
		t.Fatalf("otro conjunto no entra en el tope: %v", err)
	}
	wantSpent("un rechazo no reserva", 14000)
	release(raised)
	wantSpent("vuelve a lo del primero", 6000)
}

// Dos activaciones a la vez en el mismo conjunto cuentan un solo presupuesto.
func TestClaimExecutionHoldsConcurrently(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	hold := domain.BudgetHold{HolderID: "201", Amount: domain.MoneyFromPesos(6000)}
	ids := make([]int64, 6)
	for i := range ids {
		ids[i] = approvedRec(t, s).ID
	}
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.ClaimExecution(ctx, id, "2026-12-12", hold.Amount, hold); err != nil {
				t.Errorf("recomendación %d: %v", id, err)
			}
		}()
	}
	wg.Wait()
	if g, _, _ := s.GetSpendGuard(ctx, "2026-12-12"); g.SpentToday != hold.Amount {
		t.Fatalf("gasto %v, want 6000", g.SpentToday.Pesos())
	}
}
