package app

import (
	"context"
	"errors"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

const testAccount = "act_331498724"

func oneSourceEach() domain.AudienceSources {
	return domain.AudienceSources{PixelIDs: []string{"2168842219931692"}, InstagramIDs: []string{"17841405909592685"}}
}

func buyers() domain.AudienceInfo {
	return domain.AudienceInfo{ID: "52524540392467", Name: "COMPRADORES 730", Kind: domain.AudienceListCustom,
		AccountID: "331498724", Ready: true}
}

func TestProposeAudience_BuildsTheProposalWithoutWriting(t *testing.T) {
	cases := []struct {
		name     string
		spec     domain.AudienceSpec
		reader   *fakeReader
		source   string
		wantName string
	}{
		{"carrito", domain.AudienceSpec{Kind: domain.AudienceAddToCart, Days: 30}, &fakeReader{sources: oneSourceEach()},
			"2168842219931692", "MCP · Agregaron al carrito · 30 días"},
		{"instagram", domain.AudienceSpec{Kind: domain.AudienceIGEngaged, Days: 365}, &fakeReader{sources: oneSourceEach()},
			"17841405909592685", "MCP · Interactuaron en Instagram · 365 días"},
		{"similar", domain.AudienceSpec{Kind: domain.AudienceLookalike, OriginID: "52524540392467", Country: "AR", Percent: 1},
			&fakeReader{audience: buyers()}, "52524540392467", "MCP · Similar 1% AR · COMPRADORES 730"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := memstore.New()
			p, err := NewProposeAudience(tc.reader, store, testAccount).Execute(context.Background(), tc.spec)
			if err != nil {
				t.Fatal(err)
			}
			if p.Kind != domain.ProposalNewAudience || p.TargetID() != testAccount || p.After != tc.spec.Canonical() || p.Audience == nil {
				t.Fatalf("propuesta mal armada: %+v", p)
			}
			if p.Audience.SourceID != tc.source || p.Audience.Name != tc.wantName {
				t.Errorf("borrador = %+v", *p.Audience)
			}
			if _, ok := store.Get(p.ID); !ok {
				t.Error("la propuesta tiene que quedar guardada")
			}
		})
	}
}

func TestProposeAudience_Rejects(t *testing.T) {
	notMine := buyers()
	notMine.AccountID = "999"
	similar := buyers()
	similar.Kind = domain.AudienceListLookalike
	notReady := buyers()
	notReady.Ready, notReady.Status = false, "Muy chico"
	lookalike := domain.AudienceSpec{Kind: domain.AudienceLookalike, OriginID: "52524540392467", Country: "AR", Percent: 1}
	cart := domain.AudienceSpec{Kind: domain.AudienceAddToCart, Days: 30}

	cases := []struct {
		name   string
		spec   domain.AudienceSpec
		reader *fakeReader
		want   error
	}{
		{"días de más", domain.AudienceSpec{Kind: domain.AudienceVisitors, Days: 400}, &fakeReader{}, domain.ErrInvalidAudience},
		{"sin píxel", cart, &fakeReader{}, domain.ErrNoAudienceSource},
		{"dos píxeles", cart, &fakeReader{sources: domain.AudienceSources{PixelIDs: []string{"1", "2"}}}, domain.ErrAmbiguousAudienceSource},
		{"origen de otra cuenta", lookalike, &fakeReader{audience: notMine}, domain.ErrBadLookalikeOrigin},
		{"origen similar", lookalike, &fakeReader{audience: similar}, domain.ErrBadLookalikeOrigin},
		{"origen no listo", lookalike, &fakeReader{audience: notReady}, domain.ErrBadLookalikeOrigin},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewProposeAudience(tc.reader, memstore.New(), testAccount).Execute(context.Background(), tc.spec)
			if !errors.Is(err, tc.want) || domain.KindOf(err) != domain.KindInvalidInput {
				t.Errorf("err = %v (%s), want %v", err, domain.KindOf(err), tc.want)
			}
		})
	}
}

func TestConfirmAudience_CreatesExactlyTheApprovedOne(t *testing.T) {
	store := memstore.New()
	reader := &fakeReader{sources: oneSourceEach()}
	p, err := NewProposeAudience(reader, store, testAccount).Execute(context.Background(),
		domain.AudienceSpec{Kind: domain.AudiencePurchasers, Days: 180})
	if err != nil {
		t.Fatal(err)
	}
	writer, gate := &fakeWriter{}, &allowGate{}

	done, err := NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 7, "franco")
	if err != nil {
		t.Fatal(err)
	}
	c := gate.last
	if c.TargetID != testAccount || c.Type != registry.TypeNewAudience || c.MainValue != "purchasers:180d" ||
		c.Cost.Cents != 0 || c.ReducesSpend || len(c.Variables) != 1 || c.Variables[0] != registry.VariableAudience {
		t.Errorf("cambio para los frenos = %+v", c)
	}
	if writer.calls != 1 || writer.gotAudience.SourceID != "2168842219931692" || writer.gotAudience.Spec != p.Audience.Spec {
		t.Errorf("se mandó %+v", writer.gotAudience)
	}
	if done.ResultID != "120000000000001" {
		t.Errorf("tiene que devolver el id creado, got %q", done.ResultID)
	}
}

func TestConfirmAudience_RefusesWhenTheSourceChanged(t *testing.T) {
	store := memstore.New()
	reader := &fakeReader{sources: oneSourceEach()}
	p, err := NewProposeAudience(reader, store, testAccount).Execute(context.Background(),
		domain.AudienceSpec{Kind: domain.AudienceVisitors, Days: 30})
	if err != nil {
		t.Fatal(err)
	}
	reader.sources = domain.AudienceSources{PixelIDs: []string{"999"}}
	writer, gate := &fakeWriter{}, &allowGate{}

	_, err = NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 7, "franco")
	if !errors.Is(err, domain.ErrAudienceSourceDrifted) || writer.calls != 0 {
		t.Fatalf("err = %v, escrituras = %d", err, writer.calls)
	}
	if gate.released != 1 {
		t.Error("no se escribió nada: la reserva se libera")
	}
}

func TestConfirmAudience_WithRealGuards(t *testing.T) {
	reader := &fakeReader{audience: buyers()}
	cases := []struct {
		name      string
		approved  string
		wantWrite bool
	}{
		{"aprobado ese público", "lookalike:52524540392467:AR:1%", true},
		{"aprobado otro porcentaje", "lookalike:52524540392467:AR:5%", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newGateEnv(t, reader)
			recID := e.recommendAudience(t, tc.approved)
			p, err := NewProposeAudience(reader, e.props, testAccount).Execute(context.Background(),
				domain.AudienceSpec{Kind: domain.AudienceLookalike, OriginID: "52524540392467", Country: "AR", Percent: 1})
			if err != nil {
				t.Fatal(err)
			}
			_, err = e.uc.Execute(context.Background(), p.ID, recID, "franco")
			if tc.wantWrite != (err == nil) || tc.wantWrite != (e.writer.calls == 1) {
				t.Fatalf("err = %v, escrituras = %d", err, e.writer.calls)
			}
		})
	}
}

func (e gateEnv) recommendAudience(t *testing.T, main string) int64 {
	t.Helper()
	rec, err := registry.NewRecommendation(registry.NewRecommendationInput{
		TargetType: registry.TargetAccount, TargetID: testAccount, Type: registry.TypeNewAudience,
		Variable: registry.VariableAudience, MainValue: main, Hypothesis: "h", ExpectedEffect: "e",
		Baseline: registry.Metrics{},
	}, gateNow)
	if err != nil {
		t.Fatal(err)
	}
	saved, _ := e.reg.CreateRecommendation(context.Background(), rec)
	ok, _ := saved.Approve("franco", gateNow)
	if err := e.reg.UpdateRecommendationStatus(context.Background(), ok, registry.StatusProposed); err != nil {
		t.Fatal(err)
	}
	return saved.ID
}

func TestGetAudiences_PassesThrough(t *testing.T) {
	reader := &fakeReader{audiences: []domain.AudienceInfo{buyers()}}
	got, err := NewGetAudiences(reader).Execute(context.Background())
	if err != nil || len(got) != 1 || got[0].ID != "52524540392467" {
		t.Fatalf("got %+v, err %v", got, err)
	}
}
