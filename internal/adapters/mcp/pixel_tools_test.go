package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

type pixelFake struct {
	pixels []string
	hours  []domain.PixelHourCount
}

func (f pixelFake) GetAudienceSources(context.Context) (domain.AudienceSources, error) {
	return domain.AudienceSources{PixelIDs: f.pixels}, nil
}

func (f pixelFake) GetPixelHourly(context.Context, string, time.Time, time.Time) ([]domain.PixelHourCount, bool, error) {
	return f.hours, false, nil
}

func TestPixelStatsHandler_ShowsEachWindow(t *testing.T) {
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	fake := pixelFake{pixels: []string{"2168842219931692"}, hours: []domain.PixelHourCount{
		{Start: now.Add(-2 * time.Hour), Event: "PageView", Count: 1234},
		{Start: now.Add(-2 * time.Hour), Event: "AddToCart", Count: 12},
		{Start: now.Add(-50 * time.Hour), Event: "Purchase", Count: 3},
	}}
	h := pixelStatsHandler(app.NewGetPixelStatsWithClock(fake, func() time.Time { return now }))

	res, err := h(context.Background(), newRequest(map[string]any{}))
	if err != nil || res.IsError {
		t.Fatalf("esperaba éxito: err=%v out=%q", err, resultText(res))
	}
	out := resultText(res)
	for _, want := range []string{"2168842219931692", "24 horas", "3 días", "7 días", "1.234", "Carritos", "Compras", "todo el tráfico"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en:\n%s", want, out)
		}
	}
}

func TestPixelStatsHandler_ExplainsMissingPixel(t *testing.T) {
	h := pixelStatsHandler(app.NewGetPixelStats(pixelFake{}))
	res, _ := h(context.Background(), newRequest(map[string]any{}))
	if !res.IsError {
		t.Fatalf("sin píxel tiene que fallar: %q", resultText(res))
	}
}
