package mcp

import (
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func TestRankingLine_TranslatesAndFlagsLow(t *testing.T) {
	out := rankingLine(domain.AdRankings{
		Quality:    domain.RankingAboveAverage,
		Engagement: domain.RankingBelowAverage10,
		Conversion: domain.RankingUnknown,
	})

	for _, want := range []string{
		"calidad: ✅ por encima del promedio",
		"interacción: ❌ por debajo del promedio (entre el 10% más bajo)",
		"conversión: sin datos",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en:\n%s", want, out)
		}
	}
}

func TestRankingLine_NoDataExplainsWhy(t *testing.T) {
	out := rankingLine(domain.AdRankings{Quality: domain.RankingUnknown})

	if !strings.Contains(out, "500 impresiones") {
		t.Errorf("debería explicar que Meta necesita más impresiones:\n%s", out)
	}
}

func TestRankingES_AllValues(t *testing.T) {
	cases := map[domain.Ranking]string{
		domain.RankingAboveAverage:   "✅ por encima del promedio",
		domain.RankingAverage:        "en el promedio",
		domain.RankingBelowAverage35: "⚠️ por debajo del promedio (entre el 35% más bajo)",
		domain.RankingBelowAverage20: "❌ por debajo del promedio (entre el 20% más bajo)",
		domain.RankingBelowAverage10: "❌ por debajo del promedio (entre el 10% más bajo)",
		domain.RankingUnknown:        "sin datos",
		"":                           "sin datos",
	}
	for r, want := range cases {
		if got := rankingES(r); got != want {
			t.Errorf("rankingES(%q) = %q, want %q", r, got, want)
		}
	}
}
