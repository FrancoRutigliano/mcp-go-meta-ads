package app

import (
	"context"
	"log/slog"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// RecommendationReport reúne las recomendaciones de Meta con el puntaje de
// oportunidad y los nombres de las campañas a las que apuntan.
type RecommendationReport struct {
	Items []domain.Recommendation
	// Score es el puntaje de oportunidad; nil si Meta no lo informa.
	Score *float64
	// ScoreUnavailable indica que la lectura del puntaje falló (distinto de
	// que Meta no tenga puntaje).
	ScoreUnavailable bool
	// CampaignNames traduce ids de campaña a nombre. Los ids que no son de
	// campañas (conjuntos, anuncios) no están.
	CampaignNames map[string]string
}

// GetRecommendations es el caso de uso de sólo lectura de recomendaciones.
// No aplica nada: aplicar una recomendación se hace en el Administrador de
// anuncios (Principio II).
type GetRecommendations struct {
	reader ports.MetaReader
}

// NewGetRecommendations construye el caso de uso.
func NewGetRecommendations(reader ports.MetaReader) *GetRecommendations {
	return &GetRecommendations{reader: reader}
}

// Execute lee las recomendaciones. Sólo su lectura es obligatoria: si fallan el
// puntaje o los nombres, se devuelven igual y se avisa.
func (uc *GetRecommendations) Execute(ctx context.Context) (RecommendationReport, error) {
	const op = "app.GetRecommendations"

	items, err := uc.reader.GetRecommendations(ctx)
	if err != nil {
		return RecommendationReport{}, err
	}

	score, scoreErr := uc.reader.GetOpportunityScore(ctx)
	if scoreErr != nil {
		slog.Warn("no se pudo leer el puntaje de oportunidad", "op", op,
			"kind", domain.KindOf(scoreErr), "error", scoreErr.Error())
		score = nil
	}

	return RecommendationReport{
		Items:            items,
		Score:            score,
		ScoreUnavailable: scoreErr != nil,
		CampaignNames:    uc.campaignNames(ctx, items, op),
	}, nil
}

// campaignNames resuelve los nombres sólo si hay recomendaciones que mostrar.
func (uc *GetRecommendations) campaignNames(ctx context.Context, items []domain.Recommendation, op string) map[string]string {
	names := map[string]string{}
	if len(items) == 0 {
		return names
	}
	campaigns, err := uc.reader.ListCampaigns(ctx, domain.CampaignQuery{Limit: objectiveLookupLimit})
	if err != nil {
		slog.Warn("no se pudieron leer los nombres de las campañas", "op", op,
			"kind", domain.KindOf(err), "error", err.Error())
		return names
	}
	for _, c := range campaigns {
		names[c.ID] = c.Name
	}
	return names
}
