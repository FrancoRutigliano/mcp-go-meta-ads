package mcp

import (
	"context"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

func TestRecommendationsHandler_ShowsScoreAndItems(t *testing.T) {
	score := 72.0
	fake := &fakeReader{
		score:     &score,
		campaigns: []domain.Campaign{{ID: "c1", Name: "Ventas Fríos"}},
		recs: []domain.Recommendation{{
			Type: "BUDGET_LIMITED", Body: "Subí el presupuesto", LiftEstimate: "Hasta 12% más resultados",
			ScoreLift: "8", ObjectIDs: []string{"c1", "as9"}, URL: "https://adsmanager.facebook.com/x",
		}},
	}
	h := recommendationsHandler(app.NewGetRecommendations(fake))

	res, _ := h(context.Background(), newRequest(nil))
	var got metaRecsDTO
	dataOf(t, res, &got)

	if got.OpportunityScore == nil || *got.OpportunityScore != 72 || len(got.Recommendations) != 1 {
		t.Fatalf("respuesta inesperada: %+v", got)
	}
	r := got.Recommendations[0]
	if r.Type != "BUDGET_LIMITED" || r.TypeText != "Presupuesto limitado" || r.Body != "Subí el presupuesto" ||
		r.LiftEstimate != "Hasta 12% más resultados" || r.ScoreLift != "8" || r.URL != "https://adsmanager.facebook.com/x" {
		t.Errorf("recomendación inesperada: %+v", r)
	}
	if len(r.Targets) != 2 || r.Targets[0].Name != "Ventas Fríos" || r.Targets[1].ID != "as9" || r.Targets[1].Name != "" {
		t.Errorf("objetivos inesperados: %+v", r.Targets)
	}
}

func TestRecommendationsHandler_EmptyExplains(t *testing.T) {
	h := recommendationsHandler(app.NewGetRecommendations(&fakeReader{}))

	res, err := h(context.Background(), newRequest(nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var got metaRecsDTO
	dataOf(t, res, &got)

	if got.Recommendations == nil || len(got.Recommendations) != 0 || got.OpportunityScore != nil || got.ScoreUnavailable {
		t.Errorf("sin recomendaciones debe venir lista vacía y puntaje null: %s", rawResultText(res))
	}
}

func TestRecommendationTypeES_FallbackIsReadable(t *testing.T) {
	if got := recommendationTypeES("SOME_NEW_THING"); got != "some new thing" {
		t.Errorf("got %q", got)
	}
}
