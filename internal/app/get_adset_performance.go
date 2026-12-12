package app

import (
	"context"
	"log/slog"
	"sort"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// AdSetReport combina el rendimiento de un conjunto con su evaluación y, si se
// pudo leer, su configuración (entrega, aprendizaje, puja).
type AdSetReport struct {
	Insight domain.AdSetInsight
	Eval    Evaluation
	// AdSet es nil si no se pudo leer la configuración del conjunto: mejor no
	// mostrar la fase de aprendizaje que inventar una (Principio IX).
	AdSet *domain.AdSet
}

// AdSetPerformance es el resultado del caso de uso.
type AdSetPerformance struct {
	Reports []AdSetReport
	Range   domain.DateRange
	// ConfigUnavailable indica que la lectura de la configuración falló y los
	// reportes no traen fase de aprendizaje ni puja.
	ConfigUnavailable bool
}

// GetAdSetPerformance evalúa el rendimiento por conjunto de anuncios. Es el
// nivel correcto de evaluación cuando el presupuesto vive en los conjuntos.
type GetAdSetPerformance struct {
	reader ports.MetaReader
	now    func() time.Time
	th     domain.Thresholds
	su     domain.SufficiencyPolicy
}

// NewGetAdSetPerformance construye el caso de uso con reloj real.
func NewGetAdSetPerformance(reader ports.MetaReader, th domain.Thresholds, su domain.SufficiencyPolicy) *GetAdSetPerformance {
	return NewGetAdSetPerformanceWithClock(reader, th, su, time.Now)
}

// NewGetAdSetPerformanceWithClock permite inyectar un reloj (tests).
func NewGetAdSetPerformanceWithClock(reader ports.MetaReader, th domain.Thresholds, su domain.SufficiencyPolicy, now func() time.Time) *GetAdSetPerformance {
	return &GetAdSetPerformance{reader: reader, now: now, th: th, su: su}
}

// Execute devuelve los conjuntos evaluados, de mejor a peor. campaignID vacío
// consulta toda la cuenta. Si falla sólo la lectura de configuración, el
// rendimiento se devuelve igual con ConfigUnavailable en true.
func (uc *GetAdSetPerformance) Execute(ctx context.Context, campaignID string, rng *domain.DateRange) (AdSetPerformance, error) {
	const op = "app.GetAdSetPerformance"

	applied := resolveRangeWith(uc.now, rng)
	if err := applied.Valid(); err != nil {
		return AdSetPerformance{}, domain.NewError(domain.KindInvalidInput, op, err)
	}

	insights, err := uc.reader.GetAdSetInsights(ctx, domain.AdSetInsightQuery{CampaignID: campaignID, Range: applied})
	if err != nil {
		return AdSetPerformance{}, err
	}

	byID, configErr := uc.configByID(ctx, campaignID)
	if configErr != nil {
		slog.Warn("no se pudo leer la configuración de los conjuntos", "op", op,
			"kind", domain.KindOf(configErr), "error", configErr.Error())
	}

	objectives := objectivesFor(ctx, uc.reader, campaignID, op)
	days := applied.Days()
	reports := make([]AdSetReport, 0, len(insights))
	for _, in := range insights {
		reports = append(reports, AdSetReport{
			Insight: in,
			Eval:    EvaluateFor(in.Metrics, days, objectives[in.CampaignID], uc.th, uc.su),
			AdSet:   byID[in.AdSetID],
		})
	}
	sort.SliceStable(reports, func(i, j int) bool {
		a, b := reports[i], reports[j]
		return winsOver(rankingMetrics(a.Insight.Metrics, a.Eval.Objective),
			rankingMetrics(b.Insight.Metrics, b.Eval.Objective))
	})

	return AdSetPerformance{Reports: reports, Range: applied, ConfigUnavailable: configErr != nil}, nil
}

// configByID indexa la configuración de los conjuntos por id.
func (uc *GetAdSetPerformance) configByID(ctx context.Context, campaignID string) (map[string]*domain.AdSet, error) {
	sets, err := uc.reader.ListAdSets(ctx, domain.AdSetQuery{CampaignID: campaignID})
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*domain.AdSet, len(sets))
	for i := range sets {
		byID[sets[i].ID] = &sets[i]
	}
	return byID, nil
}
