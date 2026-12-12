package app

import (
	"context"
	"errors"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func TestGetRecommendations_JoinsScoreAndCampaignNames(t *testing.T) {
	fake := &fakeReader{
		recs:      []domain.Recommendation{{Type: "BUDGET_LIMITED", ObjectIDs: []string{"c1", "as9"}}},
		score:     ptrF(70),
		campaigns: []domain.Campaign{{ID: "c1", Name: "Ventas Fríos"}},
	}
	uc := NewGetRecommendations(fake)

	rep, err := uc.Execute(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rep.Score == nil || *rep.Score != 70 || rep.ScoreUnavailable {
		t.Errorf("puntaje mal resuelto: %+v", rep)
	}
	if rep.CampaignNames["c1"] != "Ventas Fríos" {
		t.Errorf("CampaignNames = %v", rep.CampaignNames)
	}
	if len(rep.Items) != 1 {
		t.Errorf("Items = %v", rep.Items)
	}
}

func TestGetRecommendations_ErrorReadingRecommendationsFails(t *testing.T) {
	sentinel := domain.NewError(domain.KindUpstream, "meta.GetRecommendations", errors.New("boom"))
	fake := &fakeReader{recsErr: sentinel}

	if _, err := NewGetRecommendations(fake).Execute(context.Background()); !errors.Is(err, sentinel) {
		t.Errorf("err = %v, want %v", err, sentinel)
	}
}

// El puntaje y los nombres son complementos: si fallan, las recomendaciones
// se devuelven igual y se avisa que falta el puntaje.
func TestGetRecommendations_ScoreAndNamesFailuresDegrade(t *testing.T) {
	fake := &fakeReader{
		recs:         []domain.Recommendation{{Type: "FRAGMENTATION", ObjectIDs: []string{"c1"}}},
		scoreErr:     domain.NewError(domain.KindUpstream, "meta.GetOpportunityScore", errors.New("boom")),
		campaignsErr: domain.NewError(domain.KindUpstream, "meta.ListCampaigns", errors.New("boom")),
	}

	rep, err := NewGetRecommendations(fake).Execute(context.Background())
	if err != nil {
		t.Fatalf("no debería fallar: %v", err)
	}
	if !rep.ScoreUnavailable || rep.Score != nil || len(rep.Items) != 1 {
		t.Errorf("degradación incorrecta: %+v", rep)
	}
}

// Sin recomendaciones no hace falta leer nombres de campañas.
func TestGetRecommendations_EmptySkipsCampaignLookup(t *testing.T) {
	fake := &fakeReader{}

	rep, err := NewGetRecommendations(fake).Execute(context.Background())
	if err != nil || len(rep.Items) != 0 {
		t.Fatalf("got %+v, %v", rep, err)
	}
	if fake.gotCampaignQ.Limit != 0 {
		t.Error("no debería listar campañas si no hay recomendaciones")
	}
}
