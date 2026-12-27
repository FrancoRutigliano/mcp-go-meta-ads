package app

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/memregistry"
	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/app/guards"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// allowGate deja pasar todo; sirve para los tests de la mecánica de propuestas.
type allowGate struct {
	released   int
	logged     []error
	authorized bool
	last       guards.Change
	results    []map[string]any
}

func (g *allowGate) Authorize(_ context.Context, id int64, c guards.Change) (registry.Recommendation, error) {
	g.authorized = true
	g.last = c
	return registry.Recommendation{ID: id}, nil
}

func (g *allowGate) Release(context.Context, registry.Recommendation, domain.Money) error {
	g.released++
	return nil
}

func (g *allowGate) LogExecution(_ context.Context, _ *int64, _ string, _, result any, err error) {
	g.logged = append(g.logged, err)
	if m, ok := result.(map[string]any); ok {
		g.results = append(g.results, m)
	}
}

var gateNow = time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC)

type gateEnv struct {
	reg    *memregistry.Store
	props  *memstore.Store
	writer *fakeWriter
	uc     *ConfirmProposal
}

// newGateEnv arma confirm_action con los frenos reales y un tope de 50.000.
func newGateEnv(t *testing.T, reader *fakeReader) gateEnv {
	t.Helper()
	loc, _ := time.LoadLocation("America/Argentina/Buenos_Aires")
	reg := memregistry.New()
	if _, err := reg.SetDailyCap(context.Background(), "2026-12-12", domain.MoneyFromPesos(50000)); err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return gateNow }
	g := guards.New(guards.Deps{Recs: reg, Spend: reg, Claimer: reg, Log: reg}, loc, clock)
	props := memstore.New()
	writer := &fakeWriter{}
	uc := NewConfirmProposalWithClock(props, reader, writer, g, slog.Default(), clock)
	return gateEnv{reg: reg, props: props, writer: writer, uc: uc}
}

func (e gateEnv) recommend(t *testing.T, typ registry.Type, v registry.Variable, target, main string, cost float64, approve bool) int64 {
	t.Helper()
	c := domain.MoneyFromPesos(cost)
	rec, err := registry.NewRecommendation(registry.NewRecommendationInput{
		TargetType: registry.TargetCampaign, TargetID: target, Type: typ, Variable: v, MainValue: main,
		Hypothesis: "h", ExpectedEffect: "e", Baseline: registry.Metrics{}, CostEstimate: &c,
	}, gateNow)
	if err != nil {
		t.Fatal(err)
	}
	saved, _ := e.reg.CreateRecommendation(context.Background(), rec)
	if approve {
		ok, _ := saved.Approve("franco", gateNow.Add(-time.Hour))
		if err := e.reg.UpdateRecommendationStatus(context.Background(), ok, registry.StatusProposed); err != nil {
			t.Fatal(err)
		}
	}
	return saved.ID
}

func gateBudget(id string, before, after float64) domain.Proposal {
	return domain.Proposal{
		ID: id, Kind: domain.ProposalBudget, CampaignID: "c1", Level: domain.LevelCampaign, EntityID: "c1",
		Budget:    &domain.BudgetDelta{Type: domain.BudgetDaily, Before: domain.MoneyFromPesos(before), After: domain.MoneyFromPesos(after)},
		ExpiresAt: gateNow.Add(time.Hour),
	}
}

func dailyCampaign(amount float64) *fakeReader {
	b := domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(amount)}
	return &fakeReader{campaign: domain.Campaign{ID: "c1", Name: "Ventas", Status: domain.CampaignActive, Budget: &b}}
}

// Criterio de aceptación del paso 3: sin aprobación no se ejecuta y queda
// registrado en executions con error.
func TestConfirmWithoutApprovalDoesNotExecuteAndIsLogged(t *testing.T) {
	e := newGateEnv(t, dailyCampaign(10000))
	id := e.recommend(t, registry.TypeBudgetUp, registry.VariableBudget, "c1", "12000", 2000, false)
	e.props.Save(gateBudget("prop_1", 10000, 12000))

	_, err := e.uc.Execute(context.Background(), "prop_1", id, "franco")

	if !errors.Is(err, registry.ErrNotApproved) {
		t.Fatalf("error = %v", err)
	}
	if e.writer.calls != 0 {
		t.Fatal("no debe llamar a Meta")
	}
	execs := e.reg.Executions()
	if len(execs) != 1 || execs[0].Error == "" || execs[0].Tool != "confirm_action" {
		t.Fatalf("executions = %+v", execs)
	}
	if _, ok := e.props.Get("prop_1"); !ok {
		t.Error("un rechazo no consume la propuesta")
	}
}

func TestConfirmApprovedBudgetExecutesOnce(t *testing.T) {
	e := newGateEnv(t, dailyCampaign(10000))
	id := e.recommend(t, registry.TypeBudgetUp, registry.VariableBudget, "c1", "12000", 2000, true)
	e.props.Save(gateBudget("prop_1", 10000, 12000))

	if _, err := e.uc.Execute(context.Background(), "prop_1", id, "franco"); err != nil {
		t.Fatalf("aprobada: %v", err)
	}
	rec, _ := e.reg.GetRecommendation(context.Background(), id)
	g, _, _ := e.reg.GetSpendGuard(context.Background(), "2026-12-12")
	if e.writer.calls != 1 || rec.Status != registry.StatusExecuted || g.SpentToday != domain.MoneyFromPesos(2000) {
		t.Fatalf("llamadas %d, estado %s, gasto %v", e.writer.calls, rec.Status, g.SpentToday.Pesos())
	}
	if execs := e.reg.Executions(); len(execs) != 1 || execs[0].Error != "" || *execs[0].RecommendationID != id {
		t.Fatalf("executions = %+v", execs)
	}

	e.props.Save(gateBudget("prop_2", 10000, 12000))
	if _, err := e.uc.Execute(context.Background(), "prop_2", id, "franco"); !errors.Is(err, registry.ErrNotApproved) {
		t.Fatalf("la misma aprobación dos veces: %v", err)
	}
}

func TestConfirmRejectsChangeOtherThanApproved(t *testing.T) {
	tests := []struct {
		name     string
		typ      registry.Type
		main     string
		proposal domain.Proposal
		want     error
	}{
		{"más plata que la aprobada", registry.TypeBudgetUp, "12000", gateBudget("p", 10000, 30000), registry.ErrChangeMismatch},
		{"bajar con una aprobación de subir", registry.TypeBudgetUp, "8000", gateBudget("p", 10000, 8000), registry.ErrChangeMismatch},
		{"otra campaña", registry.TypeBudgetUp, "12000", func() domain.Proposal {
			p := gateBudget("p", 10000, 12000)
			p.EntityID, p.CampaignID = "c2", "c2"
			return p
		}(), registry.ErrChangeMismatch},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newGateEnv(t, dailyCampaign(10000))
			id := e.recommend(t, tt.typ, registry.VariableBudget, "c1", tt.main, 2000, true)
			e.props.Save(tt.proposal)

			if _, err := e.uc.Execute(context.Background(), "p", id, "franco"); !errors.Is(err, tt.want) {
				t.Fatalf("error = %v", err)
			}
			if e.writer.calls != 0 {
				t.Fatal("no debe llamar a Meta")
			}
		})
	}
}

func TestConfirmReleasesOnlyWhenMetaSurelyRejected(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus registry.Status
		wantSpent  float64
	}{
		{"Meta rechazó el cambio", domain.NewError(domain.KindInvalidInput, "meta", errors.New("presupuesto inválido")), registry.StatusFailed, 0},
		{"timeout: no se sabe", errors.New("context deadline exceeded"), registry.StatusExecuted, 2000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newGateEnv(t, dailyCampaign(10000))
			e.writer.err = tt.err
			id := e.recommend(t, registry.TypeBudgetUp, registry.VariableBudget, "c1", "12000", 2000, true)
			e.props.Save(gateBudget("prop_1", 10000, 12000))

			if _, err := e.uc.Execute(context.Background(), "prop_1", id, "franco"); err == nil {
				t.Fatal("tiene que fallar")
			}
			rec, _ := e.reg.GetRecommendation(context.Background(), id)
			g, _, _ := e.reg.GetSpendGuard(context.Background(), "2026-12-12")
			if rec.Status != tt.wantStatus || g.SpentToday != domain.MoneyFromPesos(tt.wantSpent) {
				t.Fatalf("estado %s, gasto %v", rec.Status, g.SpentToday.Pesos())
			}
			if execs := e.reg.Executions(); len(execs) != 1 || execs[0].Error == "" {
				t.Fatalf("executions = %+v", execs)
			}
		})
	}
}

func TestConfirmLogsEvenIfCallerCancelled(t *testing.T) {
	e := newGateEnv(t, dailyCampaign(10000))
	id := e.recommend(t, registry.TypeBudgetUp, registry.VariableBudget, "c1", "12000", 2000, true)
	e.props.Save(gateBudget("prop_1", 10000, 12000))
	ctx, cancel := context.WithCancel(context.Background())
	e.writer.err = domain.NewError(domain.KindInvalidInput, "meta", errors.New("rechazado"))
	e.writer.onCall = cancel

	_, _ = e.uc.Execute(ctx, "prop_1", id, "franco")

	if rec, _ := e.reg.GetRecommendation(context.Background(), id); rec.Status != registry.StatusFailed {
		t.Fatalf("estado %s", rec.Status)
	}
}

func TestConfirmBudgetDriftReleases(t *testing.T) {
	e := newGateEnv(t, dailyCampaign(9000)) // alguien la cambió en el Business Manager
	id := e.recommend(t, registry.TypeBudgetUp, registry.VariableBudget, "c1", "12000", 2000, true)
	e.props.Save(gateBudget("prop_1", 10000, 12000))

	if _, err := e.uc.Execute(context.Background(), "prop_1", id, "franco"); !errors.Is(err, domain.ErrBudgetDrifted) {
		t.Fatalf("error = %v", err)
	}
	if rec, _ := e.reg.GetRecommendation(context.Background(), id); rec.Status != registry.StatusFailed {
		t.Fatalf("estado %s", rec.Status)
	}
}

func TestConfirmStatusChanges(t *testing.T) {
	statusProposal := func(after domain.CampaignStatus, daily *domain.Money) domain.Proposal {
		p := domain.Proposal{ID: "p", Kind: domain.ProposalCampaignStatus, CampaignID: "c1", Before: "x",
			After: string(after), DailyCost: daily, ExpiresAt: gateNow.Add(time.Hour)}
		if daily != nil {
			p.Holds = []domain.BudgetHold{{HolderID: "c1", Amount: *daily}}
		}
		return p
	}
	daily := domain.MoneyFromPesos(8000)
	t.Run("pausar no gasta y pasa con el freno activo", func(t *testing.T) {
		e := newGateEnv(t, dailyCampaign(8000))
		_ = e.reg.SetBrake(context.Background(), "2026-12-12", true, "freno")
		id := e.recommend(t, registry.TypePause, registry.VariableStatus, "c1", "", 0, true)
		e.props.Save(statusProposal(domain.CampaignPaused, nil))
		if _, err := e.uc.Execute(context.Background(), "p", id, "franco"); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("activar cuenta el presupuesto diario", func(t *testing.T) {
		e := newGateEnv(t, dailyCampaign(8000))
		id := e.recommend(t, registry.TypeActivate, registry.VariableStatus, "c1", "", 8000, true)
		e.props.Save(statusProposal(domain.CampaignActive, &daily))
		if _, err := e.uc.Execute(context.Background(), "p", id, "franco"); err != nil {
			t.Fatal(err)
		}
		if g, _, _ := e.reg.GetSpendGuard(context.Background(), "2026-12-12"); g.SpentToday != daily {
			t.Fatalf("gasto %v", g.SpentToday.Pesos())
		}
	})
	t.Run("activar con presupuesto cambiado se rechaza", func(t *testing.T) {
		e := newGateEnv(t, dailyCampaign(20000))
		id := e.recommend(t, registry.TypeActivate, registry.VariableStatus, "c1", "", 8000, true)
		e.props.Save(statusProposal(domain.CampaignActive, &daily))
		if _, err := e.uc.Execute(context.Background(), "p", id, "franco"); !errors.Is(err, domain.ErrBudgetDrifted) || e.writer.calls != 0 {
			t.Fatalf("error = %v, llamadas %d", err, e.writer.calls)
		}
	})
	t.Run("activar sin saber cuánto gasta se rechaza", func(t *testing.T) {
		e := newGateEnv(t, dailyCampaign(8000))
		id := e.recommend(t, registry.TypeActivate, registry.VariableStatus, "c1", "", 8000, true)
		e.props.Save(statusProposal(domain.CampaignActive, nil))
		if _, err := e.uc.Execute(context.Background(), "p", id, "franco"); !errors.Is(err, ErrUnknownDailyCost) {
			t.Fatalf("error = %v", err)
		}
		if e.writer.calls != 0 {
			t.Fatal("no debe llamar a Meta")
		}
	})
}

func TestConfirmWithoutRegistryRejectsEverything(t *testing.T) {
	props := memstore.New()
	props.Save(gateBudget("prop_1", 10000, 12000))
	writer := &fakeWriter{}
	uc := NewConfirmProposalWithClock(props, dailyCampaign(10000), writer, nil, slog.Default(), func() time.Time { return gateNow })

	if _, err := uc.Execute(context.Background(), "prop_1", 1, "franco"); !errors.Is(err, ErrRegistryOff) || writer.calls != 0 {
		t.Fatalf("error = %v, llamadas %d", err, writer.calls)
	}
}

func TestConfirmRequiresRecommendationID(t *testing.T) {
	g := &allowGate{}
	props := memstore.New()
	props.Save(gateBudget("prop_1", 10000, 12000))
	uc := NewConfirmProposalWithClock(props, dailyCampaign(10000), &fakeWriter{}, g, slog.Default(), func() time.Time { return gateNow })

	if _, err := uc.Execute(context.Background(), "prop_1", 0, "franco"); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("error = %v", err)
	}
	if len(g.logged) != 1 || g.logged[0] == nil {
		t.Fatalf("el rechazo queda registrado: %v", g.logged)
	}
}
