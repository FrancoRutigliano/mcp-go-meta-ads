package domain

// Ranking es un diagnóstico de relevancia de Meta: compara un anuncio con los
// que compiten por el mismo público. Meta sólo lo calcula con 500 impresiones o
// más; por debajo devuelve UNKNOWN.
type Ranking string

const (
	RankingAboveAverage   Ranking = "ABOVE_AVERAGE"
	RankingAverage        Ranking = "AVERAGE"
	RankingBelowAverage35 Ranking = "BELOW_AVERAGE_35" // entre el 35% más bajo
	RankingBelowAverage20 Ranking = "BELOW_AVERAGE_20" // entre el 20% más bajo
	RankingBelowAverage10 Ranking = "BELOW_AVERAGE_10" // entre el 10% más bajo
	RankingUnknown        Ranking = "UNKNOWN"
)

// IsBelowAverage indica si el anuncio quedó por debajo del promedio.
func (r Ranking) IsBelowAverage() bool {
	return r == RankingBelowAverage35 || r == RankingBelowAverage20 || r == RankingBelowAverage10
}

func (r Ranking) known() bool { return r != "" && r != RankingUnknown }

// AdRankings son los tres diagnósticos de relevancia de un anuncio.
type AdRankings struct {
	Quality    Ranking // calidad percibida del anuncio
	Engagement Ranking // tasa de interacción esperada
	Conversion Ranking // tasa de conversión esperada
}

// HasData indica si Meta informó al menos un diagnóstico.
func (a AdRankings) HasData() bool {
	return a.Quality.known() || a.Engagement.known() || a.Conversion.known()
}
