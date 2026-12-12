package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

const (
	// adSetDeliveryFields suma a los de presupuesto lo necesario para interpretar
	// el rendimiento de un conjunto: estado de entrega real, fase de aprendizaje
	// y cómo compra Meta la entrega.
	adSetDeliveryFields = adSetFields + ",effective_status," +
		"learning_stage_info{status,conversions,last_sig_edit_ts}," +
		"bid_strategy,optimization_goal,billing_event"

	// pageSize es el tamaño de página pedido a Meta. El default de la Graph API
	// es 25, y una serie diaria de un mes con varias campañas lo supera enseguida.
	pageSize = 500
	// maxPages acota la paginación: protege de un bucle sin fin si Meta devolviera
	// siempre un cursor, y del rate limiting en cuentas muy grandes.
	maxPages = 10
)

// ListAdSets implementa ports.MetaReader. Lista los conjuntos de una campaña, o
// de toda la cuenta si no se indica campaña, con su configuración de entrega y
// su fase de aprendizaje.
func (c *Client) ListAdSets(ctx context.Context, q domain.AdSetQuery) ([]domain.AdSet, error) {
	const op = "meta.ListAdSets"

	node := c.accountID
	if q.CampaignID != "" {
		node = q.CampaignID
	}
	params := url.Values{}
	params.Set("fields", adSetDeliveryFields)

	rows, _, err := fetchAllPages[rawAdSet](ctx, c, node+"/adsets", params, op)
	if err != nil {
		return nil, err
	}
	out := make([]domain.AdSet, 0, len(rows))
	for _, ra := range rows {
		set, err := ra.toAdSet()
		if err != nil {
			return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
		}
		out = append(out, set)
	}
	return out, nil
}

// GetAdSetInsights implementa ports.MetaReader. Devuelve el rendimiento por
// conjunto de anuncios (level=adset) para el período pedido.
func (c *Client) GetAdSetInsights(ctx context.Context, q domain.AdSetInsightQuery) ([]domain.AdSetInsight, error) {
	const op = "meta.GetAdSetInsights"

	if err := q.Range.Valid(); err != nil {
		return nil, domain.NewError(domain.KindInvalidInput, op, err)
	}
	node := c.accountID
	if q.CampaignID != "" {
		node = q.CampaignID
	}
	params, err := insightParams(domain.LevelAdSetInsights, q.Range, op)
	if err != nil {
		return nil, err
	}

	rows, _, err := fetchAllPages[rawInsight](ctx, c, node+"/insights", params, op)
	if err != nil {
		return nil, err
	}
	out := make([]domain.AdSetInsight, 0, len(rows))
	for _, ri := range rows {
		out = append(out, domain.AdSetInsight{
			AdSetID:      ri.AdSetID,
			AdSetName:    ri.AdSetName,
			CampaignID:   ri.CampaignID,
			CampaignName: ri.CampaignName,
			Range:        rangeOf(ri),
			Metrics:      metricsFrom(ri),
		})
	}
	return out, nil
}

// GetDailyInsights implementa ports.MetaReader. Devuelve el rendimiento día por
// día (time_increment=1) del nivel pedido. Es la base para ver fluctuaciones,
// fatiga y ritmo de gasto, que los totales del período esconden.
func (c *Client) GetDailyInsights(ctx context.Context, q domain.DailyQuery) (domain.DailySeries, error) {
	const op = "meta.GetDailyInsights"

	if err := q.Validate(); err != nil {
		return domain.DailySeries{}, err
	}
	node := c.accountID
	if q.EntityID != "" {
		node = q.EntityID
	}
	params, err := insightParams(q.Level, q.Range, op)
	if err != nil {
		return domain.DailySeries{}, err
	}
	params.Set("time_increment", "1")

	rows, truncated, err := fetchAllPages[rawInsight](ctx, c, node+"/insights", params, op)
	if err != nil {
		return domain.DailySeries{}, err
	}
	out := make([]domain.DailyPoint, 0, len(rows))
	dropped := 0
	for _, ri := range rows {
		id, name := entityOf(ri, q.Level)
		date := parseDate(ri.DateStart)
		// Sin fecha o sin entidad la fila no se puede ubicar en la serie: se
		// descarta en lugar de mezclarla con las demás.
		if id == "" || date.IsZero() {
			dropped++
			continue
		}
		out = append(out, domain.DailyPoint{EntityID: id, EntityName: name, Date: date, Metrics: metricsFrom(ri)})
	}
	if dropped > 0 {
		slog.Warn("filas diarias descartadas por falta de fecha o entidad", "op", op, "dropped", dropped)
	}
	return domain.DailySeries{Points: out, Truncated: truncated}, nil
}

// insightParams arma level, fields y time_range para una consulta de insights.
// Los fields suman la identidad de la entidad del nivel a las métricas comunes.
func insightParams(level domain.InsightLevel, r domain.DateRange, op string) (url.Values, error) {
	timeRange, err := json.Marshal(map[string]string{
		"since": r.Since.Format(graphDateLayout),
		"until": r.Until.Format(graphDateLayout),
	})
	if err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, err)
	}

	fields := insightFields
	switch level {
	case domain.LevelAdSetInsights:
		fields = "adset_id,adset_name," + insightFields
	case domain.LevelAdInsights:
		fields = "ad_id,ad_name,adset_id,adset_name," + insightFields
	}

	params := url.Values{}
	params.Set("level", string(level))
	params.Set("fields", fields)
	params.Set("time_range", string(timeRange))
	return params, nil
}

// entityOf devuelve la identidad de la fila según el nivel consultado.
func entityOf(ri rawInsight, level domain.InsightLevel) (id, name string) {
	switch level {
	case domain.LevelAdSetInsights:
		return ri.AdSetID, ri.AdSetName
	case domain.LevelAdInsights:
		return ri.AdID, ri.AdName
	default:
		return ri.CampaignID, ri.CampaignName
	}
}

// pagedEnvelope es el sobre de la Graph API con su información de paginación.
type pagedEnvelope[T any] struct {
	Data   []T `json:"data"`
	Paging struct {
		Cursors struct {
			After string `json:"after"`
		} `json:"cursors"`
		Next string `json:"next"`
	} `json:"paging"`
}

// fetchAllPages recorre la paginación por cursor hasta que Meta deja de
// informar una página siguiente, o hasta maxPages; en ese caso devuelve
// truncated=true para que el llamador pueda avisar que faltan datos. Un cursor
// repetido corta el recorrido: seguir sólo duplicaría filas. No se usa la URL de "next"
// tal cual: se re-arma la consulta con el cursor, para que el token siga
// viajando sólo en el header (Constitución, Principio I).
func fetchAllPages[T any](ctx context.Context, c *Client, path string, base url.Values, op string) (rows []T, truncated bool, err error) {
	params := url.Values{}
	for k, v := range base {
		params[k] = append([]string(nil), v...)
	}
	params.Set("limit", strconv.Itoa(pageSize))

	var out []T
	for page := 0; page < maxPages; page++ {
		body, err := c.get(ctx, path, params, op)
		if err != nil {
			return nil, false, err
		}
		var env pagedEnvelope[T]
		if err := json.Unmarshal(body, &env); err != nil {
			return nil, false, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
		}
		out = append(out, env.Data...)

		after := env.Paging.Cursors.After
		if env.Paging.Next == "" || after == "" {
			return out, false, nil
		}
		if after == params.Get("after") {
			slog.Warn("Meta repitió el cursor de paginación", "op", op, "path", path)
			return out, false, nil
		}
		params.Set("after", after)
	}
	slog.Warn("paginación cortada en el tope", "op", op, "path", path, "max_pages", maxPages, "rows", len(out))
	return out, true, nil
}
