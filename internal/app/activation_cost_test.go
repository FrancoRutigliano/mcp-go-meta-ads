package app

import (
	"context"
	"errors"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// adSetBudgetCampaign es una campaña que reparte la plata en sus conjuntos.
func adSetBudgetCampaign(status domain.CampaignStatus) domain.Campaign {
	return domain.Campaign{ID: "101", Name: "Remarketing", Status: status}
}

func ownBudgetSet(id string, status domain.CampaignStatus, b *domain.Budget) domain.AdSet {
	return domain.AdSet{ID: id, Name: "Conjunto " + id, Status: status, CampaignID: "101", Budget: b}
}

func TestProposeCampaignStatus_ActivationCost(t *testing.T) {
	lifetime := &domain.Budget{Type: domain.BudgetLifetime, Amount: domain.MoneyFromPesos(50000)}
	cases := []struct {
		name     string
		campaign domain.Campaign
		sets     []domain.AdSet
		want     *float64 // nil = no se puede calcular, así que no se puede aprobar
	}{
		{"presupuesto en la campaña", cboCampaign(domain.CampaignPaused), nil, ptr(8000.0)},
		{"presupuesto en un conjunto activo", adSetBudgetCampaign(domain.CampaignPaused),
			[]domain.AdSet{ownBudgetSet("201", domain.CampaignActive, daily(6000))}, ptr(6000.0)},
		{"suma los activos y no los pausados", adSetBudgetCampaign(domain.CampaignPaused),
			[]domain.AdSet{ownBudgetSet("201", domain.CampaignActive, daily(6000)),
				ownBudgetSet("202", domain.CampaignActive, daily(1500)),
				ownBudgetSet("203", domain.CampaignPaused, daily(9000))}, ptr(7500.0)},
		{"ningún conjunto activo: no gasta", adSetBudgetCampaign(domain.CampaignPaused),
			[]domain.AdSet{ownBudgetSet("201", domain.CampaignPaused, daily(6000))}, ptr(0.0)},
		{"un conjunto activo con presupuesto total", adSetBudgetCampaign(domain.CampaignPaused),
			[]domain.AdSet{ownBudgetSet("201", domain.CampaignActive, daily(6000)),
				ownBudgetSet("202", domain.CampaignActive, lifetime)}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := &fakeReader{campaign: tc.campaign, listedAdSets: tc.sets}
			p, err := NewProposeCampaignStatus(reader, memstore.New()).Execute(context.Background(), "101", domain.ActionActivate)
			if err != nil {
				t.Fatal(err)
			}
			a, err := ApprovalFor(p)
			if tc.want == nil {
				if !errors.Is(err, ErrUnknownDailyCost) {
					t.Fatalf("err = %v, want ErrUnknownDailyCost", err)
				}
				return
			}
			if err != nil || a.Change.Type != registry.TypeActivate || a.Change.Cost != domain.MoneyFromPesos(*tc.want) {
				t.Fatalf("aprobación = %+v, err = %v; want costo %v", a, err, *tc.want)
			}
		})
	}
}

func TestProposeCampaignStatus_AdSetReads(t *testing.T) {
	down := domain.NewError(domain.KindUpstream, "meta.ListAdSets", errors.New("caída"))
	t.Run("activar falla si no se pueden leer los conjuntos", func(t *testing.T) {
		reader := &fakeReader{campaign: adSetBudgetCampaign(domain.CampaignPaused), listErr: down}
		if _, err := NewProposeCampaignStatus(reader, memstore.New()).Execute(context.Background(), "101", domain.ActionActivate); !errors.Is(err, down) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("pausar no los necesita", func(t *testing.T) {
		reader := &fakeReader{campaign: adSetBudgetCampaign(domain.CampaignActive), listErr: down}
		if _, err := NewProposeCampaignStatus(reader, memstore.New()).Execute(context.Background(), "101", domain.ActionPause); err != nil {
			t.Fatal(err)
		}
	})
}

// firstCampaign es el caso real del 27/12: tope de 6.000 y un conjunto de 6.000.
func firstCampaign(t *testing.T) (gateEnv, *fakeReader) {
	t.Helper()
	set := ownBudgetSet("201", domain.CampaignPaused, daily(6000))
	reader := &fakeReader{campaign: adSetBudgetCampaign(domain.CampaignPaused), adSet: set, listedAdSets: []domain.AdSet{set}, ad: adWith(domain.CampaignPaused)}
	e := newGateEnv(t, reader)
	if _, err := e.reg.SetDailyCap(context.Background(), "2026-12-12", domain.MoneyFromPesos(6000)); err != nil {
		t.Fatal(err)
	}
	return e, reader
}

// activate propone, aprueba y confirma, como lo hace Duet.
func (e gateEnv) activate(t *testing.T, reader *fakeReader, kind domain.ProposalKind, id string) error {
	t.Helper()
	var p domain.Proposal
	var err error
	if kind == domain.ProposalCampaignStatus {
		p, err = NewProposeCampaignStatusWithClock(reader, e.props, e.uc.now, defaultProposalTTL).Execute(context.Background(), id, domain.ActionActivate)
	} else {
		uc := NewProposeEntityStatus(reader, e.props)
		uc.now = e.uc.now
		p, err = uc.Execute(context.Background(), kind, id, domain.ActionActivate)
	}
	if err != nil {
		t.Fatal(err)
	}
	a, err := ApprovalFor(p)
	if err != nil {
		t.Fatal(err)
	}
	rec := e.recommend(t, registry.TypeActivate, registry.VariableStatus, id, "", a.Change.Cost.Pesos(), true)
	_, err = e.uc.Execute(context.Background(), p.ID, rec, "franco")
	return err
}

func (e gateEnv) spent(t *testing.T) float64 {
	t.Helper()
	g, _, err := e.reg.GetSpendGuard(context.Background(), "2026-12-12")
	if err != nil {
		t.Fatal(err)
	}
	return g.SpentToday.Pesos()
}

func setActive(r *fakeReader) {
	r.adSet.Status = domain.CampaignActive
	r.listedAdSets = []domain.AdSet{r.adSet}
}

func TestActivatingInsideTheSameBudgetReservesOnce(t *testing.T) {
	e, reader := firstCampaign(t)

	if err := e.activate(t, reader, domain.ProposalAdSetStatus, "201"); err != nil {
		t.Fatalf("conjunto: %v", err)
	}
	setActive(reader)
	if err := e.activate(t, reader, domain.ProposalAdStatus, "301"); err != nil {
		t.Fatalf("anuncio dentro del conjunto activo: %v", err)
	}
	if err := e.activate(t, reader, domain.ProposalCampaignStatus, "101"); err != nil {
		t.Fatalf("campaña con el presupuesto en el conjunto: %v", err)
	}
	if got := e.spent(t); got != 6000 {
		t.Fatalf("reservado = %v, want 6000", got)
	}
	if e.writer.calls != 3 {
		t.Fatalf("escrituras = %d, want 3", e.writer.calls)
	}
}

// Que cuente una vez no abre el tope: otro conjunto suma lo suyo.
func TestActivatingAnotherBudgetStillHitsTheCap(t *testing.T) {
	e, reader := firstCampaign(t)
	if err := e.activate(t, reader, domain.ProposalAdSetStatus, "201"); err != nil {
		t.Fatal(err)
	}
	reader.adSet = ownBudgetSet("202", domain.CampaignPaused, daily(1000))
	if err := e.activate(t, reader, domain.ProposalAdSetStatus, "202"); !errors.Is(err, registry.ErrDailyCapExceeded) {
		t.Fatalf("err = %v, want daily_cap_exceeded", err)
	}
}

// Un conjunto prendido a mano no reservó nada: su primer anuncio sí reserva.
func TestActivatingInAnUnreservedAdSetReserves(t *testing.T) {
	e, reader := firstCampaign(t)
	setActive(reader)
	reader.adSet.Budget = daily(20000)
	if err := e.activate(t, reader, domain.ProposalAdStatus, "301"); !errors.Is(err, registry.ErrDailyCapExceeded) {
		t.Fatalf("err = %v, want daily_cap_exceeded", err)
	}
}

func TestConfirmCampaignActivation_RefusesWhenAdSetsChanged(t *testing.T) {
	e, reader := firstCampaign(t)
	setActive(reader)
	p, err := NewProposeCampaignStatusWithClock(reader, e.props, e.uc.now, defaultProposalTTL).Execute(context.Background(), "101", domain.ActionActivate)
	if err != nil {
		t.Fatal(err)
	}
	rec := e.recommend(t, registry.TypeActivate, registry.VariableStatus, "101", "", 6000, true)
	// Mismo total, pero ahora lo gasta otro conjunto.
	reader.listedAdSets = []domain.AdSet{ownBudgetSet("202", domain.CampaignActive, daily(6000))}

	if _, err := e.uc.Execute(context.Background(), p.ID, rec, "franco"); !errors.Is(err, domain.ErrBudgetDrifted) {
		t.Fatalf("err = %v, want ErrBudgetDrifted", err)
	}
	if e.writer.calls != 0 || e.spent(t) != 0 {
		t.Fatalf("no tiene que escribir ni dejar reserva: %d escrituras, %v", e.writer.calls, e.spent(t))
	}
}

// Si Meta rechaza el anuncio, el conjunto sigue activo y su reserva queda.
func TestRejectedAdKeepsTheAdSetReservation(t *testing.T) {
	e, reader := firstCampaign(t)
	if err := e.activate(t, reader, domain.ProposalAdSetStatus, "201"); err != nil {
		t.Fatal(err)
	}
	setActive(reader)
	e.writer.err = domain.NewError(domain.KindInvalidInput, "meta", errors.New("rechazado"))
	if err := e.activate(t, reader, domain.ProposalAdStatus, "301"); err == nil {
		t.Fatal("tiene que fallar")
	}
	if got := e.spent(t); got != 6000 {
		t.Fatalf("reservado = %v, want 6000", got)
	}
}
