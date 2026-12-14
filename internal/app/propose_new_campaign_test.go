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

const testPixel = "2168842219931692"

func pixelReader(pixels ...string) *fakeReader {
	return &fakeReader{sources: domain.AudienceSources{PixelIDs: pixels}}
}

func campaignRequest(t *testing.T, changes ...string) domain.NewCampaignRequest {
	t.Helper()
	r := domain.NewCampaignRequest{Name: "Ventas gorras", DailyBudget: domain.MoneyFromPesos(5000)}
	for _, s := range changes {
		c, err := domain.ParseTargetingChange(s)
		if err != nil {
			t.Fatal(err)
		}
		r.Targeting = append(r.Targeting, c)
	}
	return r
}

func TestProposeNewCampaign_SavesDraftWithPixel(t *testing.T) {
	store := memstore.New()

	p, err := NewProposeNewCampaign(pixelReader(testPixel), store, "act_331498724").
		Execute(context.Background(), campaignRequest(t, "age:25-45"))

	if err != nil {
		t.Fatal(err)
	}
	d := p.NewCampaign
	if p.Kind != domain.ProposalNewCampaign || p.TargetID() != "act_331498724" || d == nil {
		t.Fatalf("propuesta = %+v", p)
	}
	if d.PixelID != testPixel || d.DailyBudget != domain.MoneyFromPesos(5000) || d.Name != "Ventas gorras" {
		t.Errorf("borrador = %+v", d)
	}
	if got := d.Targeting.Current(domain.DimAge); got != "age:25-45" {
		t.Errorf("edad = %q", got)
	}
	if _, ok := store.Get(p.ID); !ok {
		t.Error("la propuesta tiene que quedar guardada")
	}
}

func TestProposeNewCampaign_Rejects(t *testing.T) {
	cases := []struct {
		name   string
		reader *fakeReader
		req    domain.NewCampaignRequest
		want   error
	}{
		{"sin píxel", pixelReader(), campaignRequest(t), domain.ErrNoAudienceSource},
		{"dos píxeles", pixelReader("1", "2"), campaignRequest(t), domain.ErrAmbiguousAudienceSource},
		{"sin nombre", pixelReader(testPixel), domain.NewCampaignRequest{DailyBudget: domain.MoneyFromPesos(5000)}, domain.ErrInvalidNewCampaign},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := memstore.New()
			_, err := NewProposeNewCampaign(tc.reader, store, "act_331498724").Execute(context.Background(), tc.req)
			if !errors.Is(err, tc.want) || domain.KindOf(err) != domain.KindInvalidInput {
				t.Fatalf("err = %v, want %v (InvalidInput)", err, tc.want)
			}
		})
	}
}

func proposeCampaign(t *testing.T, reader *fakeReader) (*memstore.Store, domain.Proposal) {
	t.Helper()
	store := memstore.New()
	p, err := NewProposeNewCampaign(reader, store, "act_331498724").Execute(context.Background(), campaignRequest(t))
	if err != nil {
		t.Fatal(err)
	}
	return store, p
}

func TestConfirmNewCampaign_CreatesCampaignThenAdSetPaused(t *testing.T) {
	reader := pixelReader(testPixel)
	store, p := proposeCampaign(t, reader)
	writer, gate := &fakeWriter{campaignID: "120000000000100", adSetID: "120000000000200"}, &allowGate{}

	done, err := NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 9, "franco")

	if err != nil {
		t.Fatal(err)
	}
	c := gate.last
	if c.TargetID != "act_331498724" || c.Type != registry.TypeNewCampaign || c.MainValue != "5000.00|Ventas gorras" ||
		c.Cost.Cents != 0 || c.ReducesSpend || len(c.Variables) != 1 || c.Variables[0] != registry.VariableBudget {
		t.Errorf("cambio para los frenos = %+v", c)
	}
	if writer.gotCampaignName != "Ventas gorras" {
		t.Errorf("campaña = %q", writer.gotCampaignName)
	}
	as := writer.gotAdSet
	if as.CampaignID != "120000000000100" || as.PixelID != testPixel || as.DailyBudget != domain.MoneyFromPesos(5000) ||
		as.Name != "Ventas gorras - conjunto" {
		t.Errorf("conjunto = %+v", as)
	}
	if done.ResultID != "120000000000100" || done.ResultAdSetID != "120000000000200" {
		t.Errorf("resultado = %q / %q", done.ResultID, done.ResultAdSetID)
	}
}

func TestConfirmNewCampaign_PixelChangedDoesNotWrite(t *testing.T) {
	reader := pixelReader(testPixel)
	store, p := proposeCampaign(t, reader)
	reader.sources = domain.AudienceSources{PixelIDs: []string{"999"}}
	writer, gate := &fakeWriter{}, &allowGate{}

	_, err := NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 9, "franco")

	if !errors.Is(err, domain.ErrPixelDrifted) || writer.calls != 0 {
		t.Fatalf("err = %v, llamadas %d", err, writer.calls)
	}
	if gate.released != 1 {
		t.Errorf("no se escribió nada: la reserva se libera (liberadas %d)", gate.released)
	}
}

func TestConfirmNewCampaign_AdSetFailureIsPartial(t *testing.T) {
	reader := pixelReader(testPixel)
	store, p := proposeCampaign(t, reader)
	writer := &fakeWriter{campaignID: "120000000000100", adSetErr: domain.NewError(domain.KindInvalidInput, "meta.CreateAdSet", errors.New("presupuesto muy bajo"))}
	gate := &allowGate{}

	_, err := NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 9, "franco")

	var partial *domain.CampaignPartialError
	if !errors.As(err, &partial) || partial.CampaignID != "120000000000100" || partial.Uncertain {
		t.Fatalf("err = %v, quería campaña a medias", err)
	}
	if gate.released != 0 {
		t.Errorf("la campaña ya existe: la reserva no se libera (liberadas %d)", gate.released)
	}
	if len(gate.results) != 1 || gate.results[0]["created_id"] != "120000000000100" || gate.results[0]["partial"] != true {
		t.Errorf("el registro tiene que guardar la campaña que quedó: %+v", gate.results)
	}
}

func TestConfirmNewCampaign_UncertainCampaignIsFlagged(t *testing.T) {
	reader := pixelReader(testPixel)
	store, p := proposeCampaign(t, reader)
	writer := &fakeWriter{err: domain.NewError(domain.KindUpstream, "meta.CreateCampaign", errors.New("timeout"))}

	_, err := NewConfirmProposal(store, reader, writer, &allowGate{}, nil).Execute(context.Background(), p.ID, 9, "franco")

	if !errors.Is(err, domain.ErrCampaignUncertain) {
		t.Fatalf("err = %v, quería ErrCampaignUncertain", err)
	}
}

// Con los frenos reales: la campaña se crea sólo con el presupuesto aprobado.
func TestConfirmNewCampaign_RealGuardsCheckApprovedBudget(t *testing.T) {
	for _, tc := range []struct {
		name     string
		approved string
		wantErr  error
	}{
		{"lo mismo", "5000|Ventas gorras", nil},
		{"otro presupuesto", "3000|Ventas gorras", registry.ErrChangeMismatch},
		{"otro nombre", "5000|Otra campaña", registry.ErrChangeMismatch},
		{"otra segmentación", "5000|Ventas gorras|age:25-45", registry.ErrChangeMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := pixelReader(testPixel)
			e := newGateEnv(t, reader)
			e.writer.campaignID, e.writer.adSetID = "120000000000100", "120000000000200"
			p, err := NewProposeNewCampaign(reader, e.props, "act_331498724").Execute(context.Background(), campaignRequest(t))
			if err != nil {
				t.Fatal(err)
			}
			zero := domain.Money{}
			rec, err := registry.NewRecommendation(registry.NewRecommendationInput{
				TargetType: registry.TargetAccount, TargetID: "act_331498724", Type: registry.TypeNewCampaign,
				Variable: registry.VariableBudget, MainValue: tc.approved, Hypothesis: "h", ExpectedEffect: "e",
				Baseline: registry.Metrics{}, CostEstimate: &zero,
			}, gateNow)
			if err != nil {
				t.Fatal(err)
			}
			saved, _ := e.reg.CreateRecommendation(context.Background(), rec)
			ok, _ := saved.Approve("franco", gateNow.Add(-time.Hour))
			if err := e.reg.UpdateRecommendationStatus(context.Background(), ok, registry.StatusProposed); err != nil {
				t.Fatal(err)
			}

			_, err = e.uc.Execute(context.Background(), p.ID, saved.ID, "franco")

			if tc.wantErr == nil && err != nil {
				t.Fatalf("aprobada: %v", err)
			}
			if tc.wantErr != nil && (!errors.Is(err, tc.wantErr) || e.writer.calls != 0) {
				t.Fatalf("err = %v, llamadas %d", err, e.writer.calls)
			}
		})
	}
}
