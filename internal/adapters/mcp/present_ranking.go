package mcp

import (
	"fmt"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// rankingLine muestra los diagnósticos de relevancia del anuncio. Si Meta no
// informó ninguno, explica por qué en vez de mostrar tres "sin datos".
func rankingLine(r domain.AdRankings) string {
	if !r.HasData() {
		return "   relevancia: sin datos (Meta la calcula cuando el anuncio supera las 500 impresiones)\n"
	}
	return fmt.Sprintf("   relevancia — calidad: %s · interacción: %s · conversión: %s\n",
		rankingES(r.Quality), rankingES(r.Engagement), rankingES(r.Conversion))
}

func rankingES(r domain.Ranking) string {
	switch r {
	case domain.RankingAboveAverage:
		return "✅ por encima del promedio"
	case domain.RankingAverage:
		return "en el promedio"
	case domain.RankingBelowAverage35:
		return "⚠️ por debajo del promedio (entre el 35% más bajo)"
	case domain.RankingBelowAverage20:
		return "❌ por debajo del promedio (entre el 20% más bajo)"
	case domain.RankingBelowAverage10:
		return "❌ por debajo del promedio (entre el 10% más bajo)"
	default:
		return "sin datos"
	}
}
