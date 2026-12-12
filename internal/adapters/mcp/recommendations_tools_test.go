package mcp

import (
	"context"
	"strings"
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
	out := resultText(res)

	for _, want := range []string{
		"Puntaje de oportunidad: 72/100",
		"Presupuesto limitado",
		"Subí el presupuesto",
		"Hasta 12% más resultados",
		"+8 puntos",
		"Ventas Fríos",
		"un conjunto o anuncio (id as9)",
		"https://adsmanager.facebook.com/x",
		"Administrador de anuncios",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en:\n%s", want, out)
		}
	}
}

func TestRecommendationsHandler_EmptyExplains(t *testing.T) {
	h := recommendationsHandler(app.NewGetRecommendations(&fakeReader{}))

	res, err := h(context.Background(), newRequest(nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := resultText(res)

	if !strings.Contains(out, "no tiene recomendaciones") || !strings.Contains(out, "sin puntaje") ||
		!strings.Contains(out, "Puede ser porque") {
		t.Errorf("respuesta vacía poco clara:\n%s", out)
	}
}

func TestRecommendationTypeES_FallbackIsReadable(t *testing.T) {
	if got := recommendationTypeES("SOME_NEW_THING"); got != "some new thing" {
		t.Errorf("got %q", got)
	}
}
