package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// recommendationTimeLayout es el formato ISO 8601 que usa la Graph API.
const recommendationTimeLayout = "2006-01-02T15:04:05-0700"

// rawRecommendation es una recomendación de /act_<id>/recommendations. La
// documentación de Meta ubica opportunity_score_lift a veces dentro de
// recommendation_content y a veces afuera: se leen los dos lugares.
type rawRecommendation struct {
	Type      string          `json:"type"`
	Stage     string          `json:"recommendation_stage"`
	Time      string          `json:"recommendation_time"`
	ObjectIDs []string        `json:"object_ids"`
	URL       string          `json:"url"`
	ScoreLift json.RawMessage `json:"opportunity_score_lift"`
	Content   struct {
		Body         string          `json:"body"`
		LiftEstimate string          `json:"lift_estimate"`
		ScoreLift    json.RawMessage `json:"opportunity_score_lift"`
	} `json:"recommendation_content"`
}

// rawRecommendationGroup es cada elemento de data: agrupa recomendaciones.
type rawRecommendationGroup struct {
	Recommendations []rawRecommendation `json:"recommendations"`
}

// GetRecommendations implementa ports.MetaReader.
func (c *Client) GetRecommendations(ctx context.Context) ([]domain.Recommendation, error) {
	const op = "meta.GetRecommendations"

	groups, _, err := fetchAllPages[rawRecommendationGroup](ctx, c, c.accountID+"/recommendations", url.Values{}, op)
	if err != nil {
		return nil, err
	}
	out := []domain.Recommendation{}
	for _, g := range groups {
		for _, rr := range g.Recommendations {
			out = append(out, rr.toDomain())
		}
	}
	return out, nil
}

func (rr rawRecommendation) toDomain() domain.Recommendation {
	lift := scoreLiftOf(rr.Content.ScoreLift)
	if lift == "" {
		lift = scoreLiftOf(rr.ScoreLift)
	}
	return domain.Recommendation{
		Type:         rr.Type,
		Stage:        rr.Stage,
		Body:         rr.Content.Body,
		LiftEstimate: rr.Content.LiftEstimate,
		ScoreLift:    lift,
		ObjectIDs:    rr.ObjectIDs,
		URL:          rr.URL,
		CreatedAt:    parseRecommendationTime(rr.Time),
	}
}

// scoreLiftOf devuelve los puntos de mejora como texto numérico. Acepta un
// número o un string numérico; cualquier otra cosa (null, objetos, texto) es
// vacío para no mostrar basura.
func scoreLiftOf(raw json.RawMessage) string {
	v, ok := numberOf(raw)
	if !ok {
		return ""
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// numberOf lee un número JSON o un string con un número.
func numberOf(raw json.RawMessage) (float64, bool) {
	var n json.Number
	if err := json.Unmarshal(raw, &n); err == nil {
		v, err := n.Float64()
		return v, err == nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v, err == nil
}

// parseRecommendationTime acepta el ISO 8601 de la Graph API (+0000) y RFC 3339.
// Una fecha ilegible queda en cero: "sin fecha", no un error.
func parseRecommendationTime(s string) time.Time {
	for _, layout := range []string{recommendationTimeLayout, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// GetOpportunityScore implementa ports.MetaReader. Meta omite el campo cuando
// no hay puntaje: eso es nil, no 0. Un valor ilegible es error.
func (c *Client) GetOpportunityScore(ctx context.Context) (*float64, error) {
	const op = "meta.GetOpportunityScore"

	params := url.Values{}
	params.Set("fields", "opportunity_score")
	body, err := c.get(ctx, c.accountID, params, op)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Score json.RawMessage `json:"opportunity_score"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
	}
	if len(raw.Score) == 0 || string(raw.Score) == "null" {
		return nil, nil
	}
	v, ok := numberOf(raw.Score)
	if !ok {
		return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("puntaje ilegible: %s", raw.Score))
	}
	return &v, nil
}
