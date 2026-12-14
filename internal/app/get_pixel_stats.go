package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// PixelStatsReader es lo que el caso de uso necesita de Meta: los píxeles de la
// cuenta y sus estadísticas por hora.
type PixelStatsReader interface {
	GetAudienceSources(ctx context.Context) (domain.AudienceSources, error)
	GetPixelHourly(ctx context.Context, pixelID string, since, until time.Time) ([]domain.PixelHourCount, bool, error)
}

// PixelCounts son los eventos del embudo que interesan: visitas, carritos y compras.
type PixelCounts struct {
	PageView  int
	AddToCart int
	Purchase  int
}

// PixelWindow son los conteos de las últimas Hours horas.
type PixelWindow struct {
	Label  string
	Hours  int
	Counts PixelCounts
}

// PixelStats es el resultado: todo el tráfico de la web que vio el píxel, no
// sólo el que vino de anuncios.
type PixelStats struct {
	PixelID   string
	Windows   []PixelWindow // 24 horas, 3 días, 7 días
	Truncated bool          // Meta devolvió más horas de las que se leen
}

// pixelWindows son las ventanas pedidas, de la más corta a la más larga.
var pixelWindows = []struct {
	label string
	hours int
}{{"24 horas", 24}, {"3 días", 72}, {"7 días", 168}}

// GetPixelStats suma los eventos del píxel en las últimas 24 horas, 3 y 7 días.
type GetPixelStats struct {
	reader PixelStatsReader
	now    func() time.Time
}

// NewGetPixelStats construye el caso de uso con reloj real.
func NewGetPixelStats(reader PixelStatsReader) *GetPixelStats {
	return NewGetPixelStatsWithClock(reader, time.Now)
}

// NewGetPixelStatsWithClock permite inyectar un reloj (tests).
func NewGetPixelStatsWithClock(reader PixelStatsReader, now func() time.Time) *GetPixelStats {
	return &GetPixelStats{reader: reader, now: now}
}

// Execute lee el píxel pedido, o el único de la cuenta si no se indica.
func (uc *GetPixelStats) Execute(ctx context.Context, pixelID string) (PixelStats, error) {
	const op = "app.GetPixelStats"
	id, err := uc.choosePixel(ctx, op, strings.TrimSpace(pixelID))
	if err != nil {
		return PixelStats{}, err
	}
	until := uc.now().UTC()
	longest := pixelWindows[len(pixelWindows)-1].hours
	hours, truncated, err := uc.reader.GetPixelHourly(ctx, id, until.Add(-time.Duration(longest)*time.Hour), until)
	if err != nil {
		return PixelStats{}, err
	}
	return PixelStats{PixelID: id, Windows: sumWindows(hours, until), Truncated: truncated}, nil
}

func (uc *GetPixelStats) choosePixel(ctx context.Context, op, asked string) (string, error) {
	sources, err := uc.reader.GetAudienceSources(ctx)
	if err != nil {
		return "", err
	}
	pixels := sources.PixelIDs
	switch {
	case asked != "" && slices.Contains(pixels, asked):
		return asked, nil
	case asked != "":
		return "", domain.NewError(domain.KindNotFound, op, fmt.Errorf("el píxel %s no es de esta cuenta", asked))
	case len(pixels) == 1:
		return pixels[0], nil
	case len(pixels) == 0:
		return "", domain.NewError(domain.KindNotFound, op, fmt.Errorf("la cuenta no tiene píxeles disponibles"))
	default:
		return "", domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("la cuenta tiene varios píxeles (%s): indicá cuál", strings.Join(pixels, ", ")))
	}
}

func sumWindows(hours []domain.PixelHourCount, until time.Time) []PixelWindow {
	out := make([]PixelWindow, 0, len(pixelWindows))
	for _, w := range pixelWindows {
		from := until.Add(-time.Duration(w.hours) * time.Hour)
		var c PixelCounts
		for _, h := range hours {
			if h.Start.Before(from) || !h.Start.Before(until) {
				continue
			}
			switch h.Event {
			case "PageView":
				c.PageView += h.Count
			case "AddToCart":
				c.AddToCart += h.Count
			case "Purchase":
				c.Purchase += h.Count
			}
		}
		out = append(out, PixelWindow{Label: w.label, Hours: w.hours, Counts: c})
	}
	return out
}
