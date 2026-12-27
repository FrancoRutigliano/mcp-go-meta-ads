package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

func daily(pesos int64) *domain.Budget {
	return &domain.Budget{Type: domain.BudgetDaily, Amount: domain.Money{Cents: pesos * 100}}
}

// cboCampaign administra el presupuesto a nivel campaña ($8.000 por día).
func cboCampaign(status domain.CampaignStatus) domain.Campaign {
	return domain.Campaign{ID: "101", Name: "Ventas", Status: status, Budget: daily(8000)}
}

func adSetWith(status domain.CampaignStatus, budget *domain.Budget) domain.AdSet {
	return domain.AdSet{ID: "201", Name: "Mujeres 25-45", Status: status, CampaignID: "101", Budget: budget}
}

func adWith(status domain.CampaignStatus) domain.Ad {
	return domain.Ad{ID: "301", Name: "Video sombreros", Status: status, AdSetID: "201", CampaignID: "101"}
}

func TestProposeEntityStatus_PausesAdSetWithoutWriting(t *testing.T) {
	reader := &fakeReader{campaign: cboCampaign(domain.CampaignActive), adSet: adSetWith(domain.CampaignActive, nil)}
	store := memstore.New()
	uc := NewProposeEntityStatus(reader, store)

	p, err := uc.Execute(context.Background(), domain.ProposalAdSetStatus, "201", domain.ActionPause)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Kind != domain.ProposalAdSetStatus || p.TargetID() != "201" || p.Level != domain.LevelAdSet {
		t.Errorf("propuesta sobre la entidad equivocada: %+v", p)
	}
	if p.Before != "ACTIVE" || p.After != "PAUSED" || p.EntityName != "Mujeres 25-45" || p.CampaignName != "Ventas" {
		t.Errorf("propuesta mal armada: %+v", p)
	}
	if p.DailyCost != nil {
		t.Error("pausar no suma gasto")
	}
	if _, ok := store.Get(p.ID); !ok {
		t.Error("la propuesta tiene que quedar guardada")
	}
}

func TestProposeEntityStatus_ActivationCost(t *testing.T) {
	cases := []struct {
		name     string
		kind     domain.ProposalKind
		id       string
		campaign domain.Campaign
		adSet    domain.AdSet
		ad       domain.Ad
		want     *int64 // pesos por día; nil = no se puede calcular
	}{
		{
			name: "conjunto con presupuesto diario propio", kind: domain.ProposalAdSetStatus, id: "201",
			campaign: domain.Campaign{ID: "101", Status: domain.CampaignActive},
			adSet:    adSetWith(domain.CampaignPaused, daily(3000)),
			want:     ptr(int64(3000)),
		},
		{
			name: "conjunto dentro de una campaña con presupuesto diario", kind: domain.ProposalAdSetStatus, id: "201",
			campaign: cboCampaign(domain.CampaignActive),
			adSet:    adSetWith(domain.CampaignPaused, nil),
			want:     ptr(int64(8000)),
		},
		{
			name: "conjunto con presupuesto total", kind: domain.ProposalAdSetStatus, id: "201",
			campaign: domain.Campaign{ID: "101", Status: domain.CampaignActive},
			adSet:    adSetWith(domain.CampaignPaused, &domain.Budget{Type: domain.BudgetLifetime, Amount: domain.Money{Cents: 5_000_000}}),
			want:     nil,
		},
		{
			name: "anuncio en un conjunto con presupuesto propio", kind: domain.ProposalAdStatus, id: "301",
			campaign: domain.Campaign{ID: "101", Status: domain.CampaignActive},
			adSet:    adSetWith(domain.CampaignActive, daily(2500)),
			ad:       adWith(domain.CampaignPaused),
			want:     ptr(int64(2500)),
		},
		{
			name: "anuncio en una campaña con presupuesto diario", kind: domain.ProposalAdStatus, id: "301",
			campaign: cboCampaign(domain.CampaignActive),
			adSet:    adSetWith(domain.CampaignActive, nil),
			ad:       adWith(domain.CampaignPaused),
			want:     ptr(int64(8000)),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := &fakeReader{campaign: tc.campaign, adSet: tc.adSet, ad: tc.ad}
			p, err := NewProposeEntityStatus(reader, memstore.New()).Execute(context.Background(), tc.kind, tc.id, domain.ActionActivate)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			switch {
			case tc.want == nil && p.DailyCost != nil:
				t.Errorf("costo = %v, want desconocido", p.DailyCost.Pesos())
			case tc.want != nil && (p.DailyCost == nil || p.DailyCost.Cents != *tc.want*100):
				t.Errorf("costo = %v, want $%d por día", p.DailyCost, *tc.want)
			}
		})
	}
}

func TestProposeEntityStatus_PausedParentIsShown(t *testing.T) {
	reader := &fakeReader{campaign: cboCampaign(domain.CampaignPaused), adSet: adSetWith(domain.CampaignActive, nil), ad: adWith(domain.CampaignPaused)}
	p, err := NewProposeEntityStatus(reader, memstore.New()).Execute(context.Background(), domain.ProposalAdStatus, "301", domain.ActionActivate)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Active {
		t.Error("con la campaña pausada, activar el anuncio no empieza a gastar: Active tiene que ser false")
	}
	if p.Level != domain.LevelAd || p.EntityName != "Video sombreros" {
		t.Errorf("propuesta mal armada: %+v", p)
	}
}

func TestProposeEntityStatus_Rejects(t *testing.T) {
	cases := []struct {
		name    string
		kind    domain.ProposalKind
		id      string
		action  domain.CampaignAction
		reader  *fakeReader
		wantErr error
	}{
		{"ya pausado", domain.ProposalAdStatus, "301", domain.ActionPause,
			&fakeReader{campaign: cboCampaign(domain.CampaignActive), adSet: adSetWith(domain.CampaignActive, nil), ad: adWith(domain.CampaignPaused)},
			domain.ErrAlreadyInState},
		{"activo pero con la campaña pausada", domain.ProposalAdStatus, "301", domain.ActionActivate,
			&fakeReader{campaign: cboCampaign(domain.CampaignPaused), adSet: adSetWith(domain.CampaignActive, nil), ad: adWith(domain.CampaignActive)},
			domain.ErrParentPaused},
		{"archivado", domain.ProposalAdSetStatus, "201", domain.ActionActivate,
			&fakeReader{campaign: cboCampaign(domain.CampaignActive), adSet: adSetWith(domain.CampaignArchived, nil)},
			domain.ErrNotEditable},
		{"sin id", domain.ProposalAdStatus, "", domain.ActionPause, &fakeReader{}, nil},
		{"acción inválida", domain.ProposalAdStatus, "301", "borrar", &fakeReader{}, nil},
		{"tipo que no es de estado", domain.ProposalBudget, "301", domain.ActionPause, &fakeReader{}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewProposeEntityStatus(tc.reader, memstore.New()).Execute(context.Background(), tc.kind, tc.id, tc.action)
			if domain.KindOf(err) != domain.KindInvalidInput {
				t.Fatalf("kind = %q (%v), want invalid_input", domain.KindOf(err), err)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Errorf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestProposeEntityStatus_ReadErrorPassesThrough(t *testing.T) {
	notFound := domain.NewError(domain.KindNotFound, "meta.GetAd", errors.New("no existe"))
	_, err := NewProposeEntityStatus(&fakeReader{err: notFound}, memstore.New()).
		Execute(context.Background(), domain.ProposalAdStatus, "301", domain.ActionPause)
	if domain.KindOf(err) != domain.KindNotFound {
		t.Errorf("kind = %q, want not_found", domain.KindOf(err))
	}
}

// --- confirm ---

func savedStatusProposal(store *memstore.Store, kind domain.ProposalKind, id, before, after string, cost *domain.Money) domain.Proposal {
	now := time.Now()
	level := domain.LevelAdSet
	if kind == domain.ProposalAdStatus {
		level = domain.LevelAd
	}
	p := domain.Proposal{
		ID: "p-" + id, Kind: kind, CampaignID: "101", CampaignName: "Ventas", Level: level, EntityID: id,
		Field: "estado", Before: before, After: after, CreatedAt: now, ExpiresAt: now.Add(time.Minute), DailyCost: cost,
	}
	if cost != nil {
		p.Holds = []domain.BudgetHold{{HolderID: "101", Amount: *cost}} // cboCampaign
	}
	store.Save(p)
	return p
}

func TestConfirmEntityStatus_WritesToTheRightLevel(t *testing.T) {
	cases := []struct {
		name      string
		kind      domain.ProposalKind
		id        string
		reader    *fakeReader
		wantLevel domain.BudgetLevel
	}{
		{"conjunto", domain.ProposalAdSetStatus, "201",
			&fakeReader{campaign: cboCampaign(domain.CampaignActive), adSet: adSetWith(domain.CampaignActive, nil)}, domain.LevelAdSet},
		{"anuncio", domain.ProposalAdStatus, "301",
			&fakeReader{campaign: cboCampaign(domain.CampaignActive), adSet: adSetWith(domain.CampaignActive, nil), ad: adWith(domain.CampaignActive)}, domain.LevelAd},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := memstore.New()
			writer := &fakeWriter{}
			gate := &allowGate{}
			p := savedStatusProposal(store, tc.kind, tc.id, "ACTIVE", "PAUSED", nil)

			if _, err := NewConfirmProposal(store, tc.reader, writer, gate, nil).Execute(context.Background(), p.ID, 7, "franco"); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if writer.calls != 1 || writer.gotID != tc.id || writer.gotStatus != domain.CampaignPaused || writer.gotLevel != tc.wantLevel {
				t.Errorf("escritura = %+v", writer)
			}
			if !gate.last.ReducesSpend || gate.last.TargetID != tc.id || gate.last.Cost.Cents != 0 {
				t.Errorf("pausar tiene que bajar el gasto y no costar nada: %+v", gate.last)
			}
		})
	}
}

func TestConfirmEntityStatus_ActivationReservesTheDailyBudget(t *testing.T) {
	store := memstore.New()
	writer := &fakeWriter{}
	gate := &allowGate{}
	reader := &fakeReader{campaign: cboCampaign(domain.CampaignActive), adSet: adSetWith(domain.CampaignActive, nil), ad: adWith(domain.CampaignPaused)}
	cost := domain.Money{Cents: 800_000}
	p := savedStatusProposal(store, domain.ProposalAdStatus, "301", "PAUSED", "ACTIVE", &cost)

	if _, err := NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 7, "franco"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gate.last.ReducesSpend || gate.last.Cost.Cents != 800_000 {
		t.Errorf("activar tiene que reservar $8.000: %+v", gate.last)
	}
	if writer.gotStatus != domain.CampaignActive {
		t.Errorf("estado escrito = %s", writer.gotStatus)
	}
}

func TestConfirmEntityStatus_RefusesWhenMetaChanged(t *testing.T) {
	cost := domain.Money{Cents: 800_000}
	cases := []struct {
		name    string
		reader  *fakeReader
		before  string
		after   string
		cost    *domain.Money
		wantErr error
	}{
		{"alguien lo pausó desde el Business Manager", &fakeReader{campaign: cboCampaign(domain.CampaignActive),
			adSet: adSetWith(domain.CampaignActive, nil), ad: adWith(domain.CampaignPaused)}, "ACTIVE", "PAUSED", nil, domain.ErrStatusDrifted},
		{"subieron el presupuesto de la campaña", &fakeReader{campaign: domain.Campaign{ID: "101", Status: domain.CampaignActive, Budget: daily(12000)},
			adSet: adSetWith(domain.CampaignActive, nil), ad: adWith(domain.CampaignPaused)}, "PAUSED", "ACTIVE", &cost, domain.ErrBudgetDrifted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := memstore.New()
			writer := &fakeWriter{}
			p := savedStatusProposal(store, domain.ProposalAdStatus, "301", tc.before, tc.after, tc.cost)

			_, err := NewConfirmProposal(store, tc.reader, writer, &allowGate{}, nil).Execute(context.Background(), p.ID, 7, "franco")
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if writer.calls != 0 {
				t.Error("no se tiene que escribir nada en Meta")
			}
		})
	}
}

func TestConfirmEntityStatus_UnknownCostIsRejectedBeforeTheGate(t *testing.T) {
	store := memstore.New()
	gate := &allowGate{}
	p := savedStatusProposal(store, domain.ProposalAdSetStatus, "201", "PAUSED", "ACTIVE", nil)

	_, err := NewConfirmProposal(store, &fakeReader{}, &fakeWriter{}, gate, nil).Execute(context.Background(), p.ID, 7, "franco")
	if !errors.Is(err, ErrUnknownDailyCost) {
		t.Fatalf("err = %v, want ErrUnknownDailyCost", err)
	}
	if gate.authorized {
		t.Error("no tiene que llegar a consumir la aprobación")
	}
}

func ptr[T any](v T) *T { return &v }

// Con los frenos reales: la aprobación sirve sólo para ese anuncio y esa acción.
func TestConfirmAdPause_WithRealGuards(t *testing.T) {
	reader := &fakeReader{campaign: cboCampaign(domain.CampaignActive), adSet: adSetWith(domain.CampaignActive, nil), ad: adWith(domain.CampaignActive)}
	cases := []struct {
		name      string
		approved  string
		wantWrite bool
	}{
		{"aprobada para ese anuncio", "301", true},
		{"aprobada para otro anuncio", "302", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newGateEnv(t, reader)
			recID := e.recommend(t, registry.TypePause, registry.VariableStatus, tc.approved, "", 0, true)
			p := savedStatusProposal(e.props, domain.ProposalAdStatus, "301", "ACTIVE", "PAUSED", nil)

			_, err := e.uc.Execute(context.Background(), p.ID, recID, "franco")
			if tc.wantWrite != (err == nil) || tc.wantWrite != (e.writer.calls == 1) {
				t.Fatalf("err = %v, escrituras = %d", err, e.writer.calls)
			}
			if !tc.wantWrite && !errors.Is(err, registry.ErrChangeMismatch) {
				t.Errorf("err = %v, want ErrChangeMismatch", err)
			}
		})
	}
}

// Una pausa no puede trabarse porque falle leer el conjunto o la campaña.
type ownOnlyReader struct {
	fakeReader
	parentErr error
}

func (r *ownOnlyReader) GetCampaign(context.Context, string) (domain.Campaign, error) {
	return domain.Campaign{}, r.parentErr
}

func (r *ownOnlyReader) GetAdSet(_ context.Context, id string) (domain.AdSet, error) {
	if id == "201" && r.fakeReader.adSet.ID == "201" && r.fakeReader.ad.ID == "" {
		return r.fakeReader.adSet, nil // el conjunto es la entidad propia
	}
	return domain.AdSet{}, r.parentErr
}

func TestPause_DoesNotNeedParents(t *testing.T) {
	down := domain.NewError(domain.KindUpstream, "meta", errors.New("caída"))
	cases := []struct {
		name string
		kind domain.ProposalKind
		id   string
		r    *ownOnlyReader
	}{
		{"anuncio", domain.ProposalAdStatus, "301", &ownOnlyReader{fakeReader: fakeReader{ad: adWith(domain.CampaignActive)}, parentErr: down}},
		{"conjunto", domain.ProposalAdSetStatus, "201", &ownOnlyReader{fakeReader: fakeReader{adSet: adSetWith(domain.CampaignActive, nil)}, parentErr: down}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := memstore.New()
			p, err := NewProposeEntityStatus(tc.r, store).Execute(context.Background(), tc.kind, tc.id, domain.ActionPause)
			if err != nil {
				t.Fatalf("propose: %v", err)
			}
			writer := &fakeWriter{}
			if _, err := NewConfirmProposal(store, tc.r, writer, &allowGate{}, nil).Execute(context.Background(), p.ID, 7, "franco"); err != nil {
				t.Fatalf("confirm: %v", err)
			}
			if writer.calls != 1 || writer.gotStatus != domain.CampaignPaused {
				t.Errorf("no pausó: %+v", writer)
			}
		})
	}
}

func TestConfirm_PreWriteReadFailureReleasesTheReservation(t *testing.T) {
	down := domain.NewError(domain.KindUpstream, "meta", errors.New("caída"))
	store := memstore.New()
	gate := &allowGate{}
	cost := domain.Money{Cents: 800_000}
	p := savedStatusProposal(store, domain.ProposalAdStatus, "301", "PAUSED", "ACTIVE", &cost)

	_, err := NewConfirmProposal(store, &fakeReader{err: down}, &fakeWriter{}, gate, nil).Execute(context.Background(), p.ID, 7, "franco")
	if domain.KindOf(err) != domain.KindUpstream {
		t.Fatalf("err = %v", err)
	}
	if gate.released != 1 {
		t.Error("si no se llegó a escribir, la reserva se libera")
	}
}

func TestPropose_WrongEntityIsRejected(t *testing.T) {
	// El id es de un conjunto, pero se usó la herramienta de anuncios: Meta
	// devuelve un objeto sin adset_id.
	reader := &fakeReader{ad: domain.Ad{ID: "201", Name: "Mujeres 25-45", Status: domain.CampaignActive}}
	_, err := NewProposeEntityStatus(reader, memstore.New()).Execute(context.Background(), domain.ProposalAdStatus, "201", domain.ActionPause)
	if !errors.Is(err, domain.ErrWrongEntity) || domain.KindOf(err) != domain.KindNotFound {
		t.Errorf("err = %v", err)
	}
}

func TestActivateAd_LifetimeAdSetBudgetIsUnknownCost(t *testing.T) {
	store := memstore.New()
	reader := &fakeReader{campaign: cboCampaign(domain.CampaignActive), ad: adWith(domain.CampaignPaused),
		adSet: adSetWith(domain.CampaignActive, &domain.Budget{Type: domain.BudgetLifetime, Amount: domain.Money{Cents: 5_000_000}})}
	p, err := NewProposeEntityStatus(reader, store).Execute(context.Background(), domain.ProposalAdStatus, "301", domain.ActionActivate)
	if err != nil || p.DailyCost != nil {
		t.Fatalf("el presupuesto total del conjunto manda sobre el de la campaña: %v %+v", err, p.DailyCost)
	}
	_, err = NewConfirmProposal(store, reader, &fakeWriter{}, &allowGate{}, nil).Execute(context.Background(), p.ID, 7, "franco")
	if !errors.Is(err, ErrUnknownDailyCost) {
		t.Errorf("err = %v, want ErrUnknownDailyCost", err)
	}
}
