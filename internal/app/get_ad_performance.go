package app

import (
	"context"
	"sort"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// defaultAdLimit acota la respuesta cuando el llamador no fija un tope: una
// cuenta puede tener muchos anuncios.
const defaultAdLimit = 25

// AdReport combina el rendimiento de un anuncio con su evaluación vs umbrales.
type AdReport struct {
	Ad   domain.AdInsight
	Eval Evaluation
}

// GetAdPerformance es el caso de uso para leer y rankear anuncios.
type GetAdPerformance struct {
	reader ports.MetaReader
	now    func() time.Time
	th     domain.Thresholds
	su     domain.SufficiencyPolicy
}

// NewGetAdPerformance construye el caso de uso con reloj real.
func NewGetAdPerformance(reader ports.MetaReader, th domain.Thresholds, su domain.SufficiencyPolicy) *GetAdPerformance {
	return NewGetAdPerformanceWithClock(reader, th, su, time.Now)
}

// NewGetAdPerformanceWithClock permite inyectar un reloj (tests).
func NewGetAdPerformanceWithClock(reader ports.MetaReader, th domain.Thresholds, su domain.SufficiencyPolicy, now func() time.Time) *GetAdPerformance {
	return &GetAdPerformance{reader: reader, now: now, th: th, su: su}
}

// Execute devuelve los anuncios evaluados y ordenados de mejor a peor (por ROAS;
// los que no tienen ROAS calculable van al final, ordenados por gasto). limit<=0
// aplica el tope por defecto. campaignID vacío consulta toda la cuenta.
func (uc *GetAdPerformance) Execute(ctx context.Context, campaignID string, rng *domain.DateRange, limit int) ([]AdReport, domain.DateRange, error) {
	applied := resolveRangeWith(uc.now, rng)
	if err := applied.Valid(); err != nil {
		return nil, domain.DateRange{}, domain.NewError(domain.KindInvalidInput, "app.GetAdPerformance", err)
	}
	if limit <= 0 {
		limit = defaultAdLimit
	}

	ads, err := uc.reader.GetAdInsights(ctx, domain.AdQuery{
		CampaignID: campaignID,
		Range:      applied,
		Limit:      limit,
	})
	if err != nil {
		return nil, domain.DateRange{}, err
	}

	objectives := objectivesFor(ctx, uc.reader, campaignID, "app.GetAdPerformance")
	days := applied.Days()
	reports := make([]AdReport, 0, len(ads))
	for _, ad := range ads {
		eval := EvaluateFor(ad.Metrics, days, objectives[ad.CampaignID], uc.th, uc.su)
		reports = append(reports, AdReport{Ad: ad, Eval: eval})
	}
	sortByWinners(reports)
	return reports, applied, nil
}

// sortByWinners ordena los anuncios de mejor a peor (ver winsOver).
func sortByWinners(reports []AdReport) {
	sort.SliceStable(reports, func(i, j int) bool {
		a, b := reports[i], reports[j]
		return winsOver(rankingMetrics(a.Ad.Metrics, a.Eval.Objective),
			rankingMetrics(b.Ad.Metrics, b.Eval.Objective))
	})
}

// winsOver define el orden de mejor a peor que comparten los rankings: primero
// lo que tiene ROAS (de mayor a menor) y al final lo que no lo tiene, por gasto
// descendente. Los llamadores pasan rankingMetrics para que el ROAS de una
// campaña que no busca ventas no cuente.
func winsOver(a, b domain.Metrics) bool {
	switch {
	case a.ROAS != nil && b.ROAS != nil:
		return *a.ROAS > *b.ROAS
	case a.ROAS != nil:
		return true // los que tienen ROAS van primero
	case b.ROAS != nil:
		return false
	default:
		return a.Spend > b.Spend
	}
}
