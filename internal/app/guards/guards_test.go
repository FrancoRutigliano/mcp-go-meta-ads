package guards

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/memregistry"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

type fakeStock struct {
	in  map[string]bool
	err error
}

func (f fakeStock) InStock(_ context.Context, id string) (bool, error) { return f.in[id], f.err }

var fixedNow = time.Date(2026, 12, 13, 1, 30, 0, 0, time.UTC) // 12/12 22:30 en Buenos Aires

const today = "2026-12-12"

type env struct {
	g     *Guards
	store *memregistry.Store
	recID int64
}

// setup deja una recomendación aprobada (budget_up sobre as1 a 12000, costo
// estimado 1000) y un tope de 10000 sin gasto.
func setup(t *testing.T, stock fakeStock) env {
	t.Helper()
	ctx := context.Background()
	store := memregistry.New()
	cost := domain.MoneyFromPesos(1000)
	rec, err := registry.NewRecommendation(registry.NewRecommendationInput{
		TargetType: registry.TargetAdSet, TargetID: "as1", Type: registry.TypeBudgetUp, Variable: registry.VariableBudget,
		MainValue: "12000", Hypothesis: "h", ExpectedEffect: "e", Baseline: registry.Metrics{}, CostEstimate: &cost,
	}, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	saved, _ := store.CreateRecommendation(ctx, rec)
	approved, _ := saved.Approve("franco", fixedNow.Add(-time.Hour))
	if err := store.UpdateRecommendationStatus(ctx, approved, registry.StatusProposed); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetDailyCap(ctx, today, domain.MoneyFromPesos(10000)); err != nil {
		t.Fatal(err)
	}
	g := New(Deps{Recs: store, Spend: store, Claimer: store, Stock: stock, Log: store},
		mustLoc(t), func() time.Time { return fixedNow })
	return env{g: g, store: store, recID: saved.ID}
}

func mustLoc(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func change() Change {
	return Change{TargetID: "as1", Type: registry.TypeBudgetUp, MainValue: "12000",
		Variables: []registry.Variable{registry.VariableBudget}, Cost: domain.MoneyFromPesos(1000)}
}

func TestAuthorizeHappyPathClaimsOnce(t *testing.T) {
	e := setup(t, fakeStock{})
	ctx := context.Background()

	rec, err := e.g.Authorize(ctx, e.recID, change())
	if err != nil {
		t.Fatalf("autorizar: %v", err)
	}
	if rec.ID != e.recID {
		t.Errorf("recomendación %d", rec.ID)
	}
	stored, _ := e.store.GetRecommendation(ctx, e.recID)
	if stored.Status != registry.StatusExecuted {
		t.Errorf("tras autorizar queda %s, quería executed", stored.Status)
	}
	g, _, _ := e.store.GetSpendGuard(ctx, today)
	if g.SpentToday != domain.MoneyFromPesos(1000) {
		t.Errorf("gasto reservado = %v", g.SpentToday.Pesos())
	}
	if _, err := e.g.Authorize(ctx, e.recID, change()); !errors.Is(err, registry.ErrNotApproved) {
		t.Errorf("una aprobación no se usa dos veces: %v", err)
	}
}

func TestAuthorizeConcurrentClaimsOnlyOneWins(t *testing.T) {
	e := setup(t, fakeStock{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.g.Authorize(context.Background(), e.recID, change()); err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("ganaron %d ejecuciones, tiene que ser exactamente 1", wins)
	}
}

func TestAuthorizeRejections(t *testing.T) {
	tests := []struct {
		name   string
		id     int64
		mutate func(*Change)
		want   error
	}{
		{"sin id", 0, nil, registry.ErrNotApproved},
		{"inexistente", 99, nil, registry.ErrNotApproved},
		{"otro objeto", 1, func(c *Change) { c.TargetID = "as2" }, registry.ErrChangeMismatch},
		{"otro tipo", 1, func(c *Change) { c.Type = registry.TypeBudgetDown }, registry.ErrChangeMismatch},
		{"otro valor que el aprobado", 1, func(c *Change) { c.MainValue = "100000" }, registry.ErrChangeMismatch},
		{"cuesta más que lo estimado", 1, func(c *Change) { c.Cost = domain.MoneyFromPesos(1001) }, registry.ErrChangeMismatch},
		{"costo negativo", 1, func(c *Change) { c.Cost = domain.Money{Cents: -1} }, registry.ErrInvalidCost},
		{"dos variables", 1, func(c *Change) { c.Variables = append(c.Variables, registry.VariableCopy) }, registry.ErrMultipleVariables},
		{"otra variable", 1, func(c *Change) { c.Variables = []registry.Variable{registry.VariableCopy} }, registry.ErrChangeMismatch},
		{"sin variables", 1, func(c *Change) { c.Variables = nil }, registry.ErrChangeMismatch},
		{"producto sin stock", 1, func(c *Change) { c.ProductID = "p9" }, registry.ErrOutOfStock},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := setup(t, fakeStock{in: map[string]bool{"p1": true}})
			c := change()
			if tt.mutate != nil {
				tt.mutate(&c)
			}
			id := tt.id
			if id == 1 {
				id = e.recID
			}
			if _, err := e.g.Authorize(context.Background(), id, c); !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, quería %v", err, tt.want)
			}
			stored, _ := e.store.GetRecommendation(context.Background(), e.recID)
			if stored.Status != registry.StatusApproved {
				t.Errorf("un rechazo no debe consumir la aprobación: %s", stored.Status)
			}
		})
	}
}

func TestAuthorizeStockOK(t *testing.T) {
	e := setup(t, fakeStock{in: map[string]bool{"p1": true}})
	c := change()
	c.ProductID = "p1"

	if _, err := e.g.Authorize(context.Background(), e.recID, c); err != nil {
		t.Fatalf("con stock: %v", err)
	}
}

func TestAuthorizeStockLookupFailsClosed(t *testing.T) {
	e := setup(t, fakeStock{err: errors.New("tiendanube caída")})
	c := change()
	c.ProductID = "p1"

	_, err := e.g.Authorize(context.Background(), e.recID, c)
	if err == nil || errors.Is(err, registry.ErrOutOfStock) {
		t.Fatalf("si no se puede consultar el stock, se rechaza con el error de origen: %v", err)
	}
}

func TestAuthorizeExpiredApproval(t *testing.T) {
	e := setup(t, fakeStock{})
	late := New(Deps{Recs: e.store, Spend: e.store, Claimer: e.store, Stock: fakeStock{}, Log: e.store},
		mustLoc(t), func() time.Time { return fixedNow.Add(MaxApprovalAge) })

	if _, err := late.Authorize(context.Background(), e.recID, change()); !errors.Is(err, registry.ErrApprovalExpired) {
		t.Fatalf("error = %v", err)
	}
}

func TestAuthorizeSpendCap(t *testing.T) {
	ctx := context.Background()
	t.Run("supera el tope", func(t *testing.T) {
		e := setup(t, fakeStock{})
		_, _ = e.store.SetDailyCap(ctx, today, domain.MoneyFromPesos(500))
		if _, err := e.g.Authorize(ctx, e.recID, change()); !errors.Is(err, registry.ErrDailyCapExceeded) {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("freno activo", func(t *testing.T) {
		e := setup(t, fakeStock{})
		_ = e.store.SetBrake(ctx, today, true, "gasto sin ventas")
		if _, err := e.g.Authorize(ctx, e.recID, change()); !errors.Is(err, registry.ErrBrakeActive) {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("tope nunca fijado", func(t *testing.T) {
		store := memregistry.New()
		g := New(Deps{Recs: store, Spend: store, Claimer: store, Stock: fakeStock{}, Log: store}, mustLoc(t), func() time.Time { return fixedNow })
		if err := g.RequireUnderCap(ctx, domain.Money{}); !errors.Is(err, registry.ErrDailyCapMissing) {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("usa la fecha de Argentina", func(t *testing.T) {
		e := setup(t, fakeStock{})
		// A la 1:30 UTC del 13 todavía es 12 en Argentina: usa la fila del 12.
		if err := e.g.RequireUnderCap(ctx, domain.MoneyFromPesos(9000)); err != nil {
			t.Fatalf("error = %v", err)
		}
		if _, found, _ := e.store.GetSpendGuard(ctx, "2026-12-13"); found {
			t.Error("no debe crear la fila del 13")
		}
	})
}

func TestReleaseRefundsAndFails(t *testing.T) {
	e := setup(t, fakeStock{})
	ctx := context.Background()
	rec, _ := e.g.Authorize(ctx, e.recID, change())

	if err := e.g.Release(ctx, rec, change().Cost); err != nil {
		t.Fatal(err)
	}
	stored, _ := e.store.GetRecommendation(ctx, e.recID)
	g, _, _ := e.store.GetSpendGuard(ctx, today)
	if stored.Status != registry.StatusFailed || g.SpentToday.Cents != 0 {
		t.Errorf("estado %s, gasto %v", stored.Status, g.SpentToday.Pesos())
	}
}

func TestLogExecutionRecordsSuccessAndError(t *testing.T) {
	e := setup(t, fakeStock{})
	id := e.recID

	e.g.LogExecution(context.Background(), &id, "confirm_action", map[string]any{"proposal_id": "p"}, map[string]any{"ok": true}, nil)
	e.g.LogExecution(context.Background(), nil, "confirm_action", map[string]any{}, nil, registry.ErrNotApproved)

	got := e.store.Executions()
	if len(got) != 2 {
		t.Fatalf("se esperaban 2 registros, hay %d", len(got))
	}
	ok, failed := got[0], got[1]
	if ok.Error != "" || *ok.RecommendationID != id || !ok.ExecutedAt.Equal(fixedNow) {
		t.Errorf("registro ok = %+v", ok)
	}
	var params map[string]string
	if err := json.Unmarshal(ok.Params, &params); err != nil || params["proposal_id"] != "p" {
		t.Errorf("params = %s", ok.Params)
	}
	if failed.Error == "" || failed.RecommendationID != nil || failed.Result != nil {
		t.Errorf("registro con error = %+v", failed)
	}
}

func TestSpendReducingChangesPassBrakeAndMissingCap(t *testing.T) {
	ctx := context.Background()
	pause := func(t *testing.T, store *memregistry.Store) int64 {
		rec, _ := registry.NewRecommendation(registry.NewRecommendationInput{
			TargetType: registry.TargetCampaign, TargetID: "c1", Type: registry.TypePause, Variable: registry.VariableStatus,
			Hypothesis: "h", ExpectedEffect: "e", Baseline: registry.Metrics{},
		}, fixedNow)
		saved, _ := store.CreateRecommendation(ctx, rec)
		ok, _ := saved.Approve("franco", fixedNow)
		if err := store.UpdateRecommendationStatus(ctx, ok, registry.StatusProposed); err != nil {
			t.Fatal(err)
		}
		return saved.ID
	}
	pauseChange := Change{TargetID: "c1", Type: registry.TypePause, Variables: []registry.Variable{registry.VariableStatus}, ReducesSpend: true}

	t.Run("con freno activo pausar pasa y subir no", func(t *testing.T) {
		e := setup(t, fakeStock{})
		_ = e.store.SetBrake(ctx, today, true, "gasto sin ventas")
		id := pause(t, e.store)
		if _, err := e.g.Authorize(ctx, id, pauseChange); err != nil {
			t.Fatalf("pausar con freno: %v", err)
		}
		if _, err := e.g.Authorize(ctx, e.recID, change()); !errors.Is(err, registry.ErrBrakeActive) {
			t.Fatalf("subir con freno: %v", err)
		}
	})
	t.Run("sin tope pausar pasa", func(t *testing.T) {
		store := memregistry.New()
		g := New(Deps{Recs: store, Spend: store, Claimer: store, Stock: fakeStock{}, Log: store}, mustLoc(t), func() time.Time { return fixedNow })
		id := pause(t, store)
		if _, err := g.Authorize(ctx, id, pauseChange); err != nil {
			t.Fatalf("pausar sin tope: %v", err)
		}
		if rec, _ := store.GetRecommendation(ctx, id); rec.Status != registry.StatusExecuted {
			t.Fatalf("estado %s", rec.Status)
		}
		if _, err := g.Authorize(ctx, id, pauseChange); !errors.Is(err, registry.ErrNotApproved) {
			t.Fatalf("una sola vez: %v", err)
		}
	})
	t.Run("un cambio que baja no puede tener costo", func(t *testing.T) {
		e := setup(t, fakeStock{})
		c := pauseChange
		c.Cost = domain.MoneyFromPesos(1)
		id := pause(t, e.store)
		if _, err := e.g.Authorize(ctx, id, c); !errors.Is(err, registry.ErrInvalidCost) {
			t.Fatalf("error = %v", err)
		}
	})
}

// El costo aprobado y los presupuestos que se reservan no pueden divergir.
func TestAuthorizeRejectsCostOtherThanItsHolds(t *testing.T) {
	e := setup(t, fakeStock{})
	c := change()
	c.Holds = []domain.BudgetHold{{HolderID: "as1", Amount: domain.MoneyFromPesos(5000)}}

	if _, err := e.g.Authorize(context.Background(), e.recID, c); !errors.Is(err, registry.ErrInvalidCost) {
		t.Fatalf("error = %v, want ErrInvalidCost", err)
	}
	if rec, _ := e.store.GetRecommendation(context.Background(), e.recID); rec.Status != registry.StatusApproved {
		t.Errorf("no tiene que gastar la aprobación: %s", rec.Status)
	}
}
