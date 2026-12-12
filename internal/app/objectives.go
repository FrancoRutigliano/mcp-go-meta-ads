package app

import (
	"context"
	"log/slog"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// objectiveLookupLimit es el tope de campañas leídas para conocer su objetivo.
// Una campaña que quede afuera se evalúa por ventas, como antes.
const objectiveLookupLimit = 500

// objectivesFor indexa el tipo de objetivo por campaña. Con campaignID lee sólo
// esa campaña; vacío, lista las de la cuenta. Si la lectura falla devuelve un
// mapa vacío: el reporte se evalúa por ventas en lugar de cortarse, y la falla
// queda en el log.
func objectivesFor(ctx context.Context, reader ports.MetaReader, campaignID, op string) map[string]domain.ObjectiveKind {
	campaigns, err := readCampaigns(ctx, reader, campaignID)
	if err != nil {
		slog.Warn("no se pudo leer el objetivo de las campañas; se evalúa por ventas", "op", op,
			"kind", domain.KindOf(err), "error", err.Error())
		return map[string]domain.ObjectiveKind{}
	}
	if campaignID == "" && len(campaigns) >= objectiveLookupLimit {
		slog.Warn("se alcanzó el tope de campañas leídas; las que queden afuera se evalúan por ventas",
			"op", op, "tope", objectiveLookupLimit)
	}
	out := make(map[string]domain.ObjectiveKind, len(campaigns))
	for _, c := range campaigns {
		out[c.ID] = domain.ObjectiveKindOf(c.Objective)
	}
	return out
}

func readCampaigns(ctx context.Context, reader ports.MetaReader, campaignID string) ([]domain.Campaign, error) {
	if campaignID == "" {
		return reader.ListCampaigns(ctx, domain.CampaignQuery{Limit: objectiveLookupLimit})
	}
	c, err := reader.GetCampaign(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	return []domain.Campaign{c}, nil
}

// rankingMetrics devuelve una copia de las métricas para ordenar: el ROAS de
// una campaña que no busca ventas "no aplica", así que no puede ganarle a una
// de ventas.
func rankingMetrics(m domain.Metrics, k domain.ObjectiveKind) domain.Metrics {
	if !k.SeeksSales() {
		m.ROAS = nil
	}
	return m
}
