package meta

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// rawPixelBucket es una hora de GET /{pixel}/stats?aggregation=event.
type rawPixelBucket struct {
	StartTime string `json:"start_time"`
	Data      []struct {
		Value string `json:"value"`
		Count int    `json:"count"`
	} `json:"data"`
}

// pixelTimeLayout es el formato de start_time en las estadísticas del píxel.
const pixelTimeLayout = "2006-01-02T15:04:05-0700"

// GetPixelHourly lee las estadísticas del píxel agrupadas por evento, hora por
// hora, entre since y until. Es sólo lectura. truncated avisa que la
// paginación se cortó en el tope y faltan horas.
func (c *Client) GetPixelHourly(ctx context.Context, pixelID string, since, until time.Time) ([]domain.PixelHourCount, bool, error) {
	const op = "meta.GetPixelHourly"
	if !isNumeric(pixelID) {
		return nil, false, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("id de píxel inválido: %q", pixelID))
	}
	params := url.Values{
		"aggregation": {"event"},
		"start_time":  {strconv.FormatInt(since.Unix(), 10)},
		"end_time":    {strconv.FormatInt(until.Unix(), 10)},
	}
	buckets, truncated, err := fetchAllPages[rawPixelBucket](ctx, c, pixelID+"/stats", params, op)
	if err != nil {
		return nil, false, err
	}
	var out []domain.PixelHourCount
	for _, b := range buckets {
		start, err := time.Parse(pixelTimeLayout, b.StartTime)
		if err != nil {
			return nil, false, domain.NewError(domain.KindUpstream, op, fmt.Errorf("start_time %q: %w", b.StartTime, err))
		}
		for _, e := range b.Data {
			out = append(out, domain.PixelHourCount{Start: start.UTC(), Event: e.Value, Count: e.Count})
		}
	}
	return out, truncated, nil
}

// isNumeric dice si s es un id de Meta: sólo dígitos, no vacío.
func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
