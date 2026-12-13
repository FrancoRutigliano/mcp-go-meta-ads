// Package meta es el adaptador de salida hacia la Meta Graph API. Es la ÚNICA
// pieza del sistema que conoce el token y habla con Meta (Constitución III).
// Traduce respuestas a entidades del dominio y errores a errores semánticos.
package meta

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

const (
	defaultBaseURL    = "https://graph.facebook.com"
	defaultInterval   = 200 * time.Millisecond
	defaultMaxRetries = 2
	defaultBackoff    = 500 * time.Millisecond
	// defaultTimeout cubre las consultas de insights sobre rangos amplios (varios
	// meses con breakdowns), que en la Graph API superan holgadamente los 30s.
	defaultTimeout = 120 * time.Second

	campaignFields = "id,name,status,objective,daily_budget,lifetime_budget"
	adSetFields    = "id,name,status,campaign_id,daily_budget,lifetime_budget"
	// adInsightFields suma la identidad del anuncio y los diagnósticos de
	// relevancia, que Meta sólo calcula a nivel anuncio.
	adInsightFields = "ad_id,ad_name,quality_ranking,engagement_rate_ranking,conversion_rate_ranking," + insightFields
	insightFields   = "campaign_id,campaign_name,spend,impressions,clicks,reach,ctr,cpc,date_start,date_stop," +
		"frequency,inline_link_clicks,inline_link_click_ctr,purchase_roas,actions,action_values,cost_per_action_type," +
		"outbound_clicks,video_thruplay_watched_actions"
)

// Client implementa ports.MetaReader contra la Graph API.
type Client struct {
	http       *http.Client
	baseURL    string
	apiVersion string
	accountID  string
	token      string
	limiter    *Limiter
	maxRetries int
	backoff    time.Duration
}

// Compile-time: el cliente satisface los puertos del dominio.
var (
	_ ports.MetaReader = (*Client)(nil)
	_ ports.MetaWriter = (*Client)(nil)
)

// Option configura el cliente.
type Option func(*Client)

// WithBaseURL sobreescribe el host de la Graph API (tests con httptest).
func WithBaseURL(u string) Option { return func(c *Client) { c.baseURL = u } }

// WithHTTPClient inyecta un *http.Client propio.
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// WithLimiter inyecta un limiter (tests usan intervalo 0).
func WithLimiter(l *Limiter) Option { return func(c *Client) { c.limiter = l } }

// WithRetry configura los reintentos ante rate limiting y el backoff base.
func WithRetry(maxRetries int, backoff time.Duration) Option {
	return func(c *Client) {
		c.maxRetries = maxRetries
		c.backoff = backoff
	}
}

// New construye el cliente con la credencial y la cuenta objetivo. El token se
// guarda en memoria y nunca se expone en logs ni en errores.
func New(token, accountID, apiVersion string, opts ...Option) *Client {
	c := &Client{
		http:       &http.Client{Timeout: defaultTimeout},
		baseURL:    defaultBaseURL,
		apiVersion: apiVersion,
		accountID:  accountID,
		token:      token,
		limiter:    NewLimiter(defaultInterval),
		maxRetries: defaultMaxRetries,
		backoff:    defaultBackoff,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// ListCampaigns implementa ports.MetaReader.
func (c *Client) ListCampaigns(ctx context.Context, q domain.CampaignQuery) ([]domain.Campaign, error) {
	const op = "meta.ListCampaigns"

	params := url.Values{}
	params.Set("fields", campaignFields)
	if q.Limit > 0 {
		params.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.OnlyActive {
		params.Set("effective_status", `["ACTIVE"]`)
	}

	body, err := c.get(ctx, c.accountID+"/campaigns", params, op)
	if err != nil {
		return nil, err
	}
	campaigns, err := parseCampaigns(body)
	if err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
	}
	return campaigns, nil
}

// GetInsights implementa ports.MetaReader. CampaignID vacío consulta a nivel de
// cuenta con desglose por campaña.
func (c *Client) GetInsights(ctx context.Context, q domain.InsightQuery) ([]domain.Insight, error) {
	const op = "meta.GetInsights"

	if err := q.Range.Valid(); err != nil {
		return nil, domain.NewError(domain.KindInvalidInput, op, err)
	}

	node := c.accountID
	if q.CampaignID != "" {
		node = q.CampaignID
	}

	timeRange, err := json.Marshal(map[string]string{
		"since": q.Range.Since.Format(graphDateLayout),
		"until": q.Range.Until.Format(graphDateLayout),
	})
	if err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, err)
	}

	params := url.Values{}
	params.Set("level", "campaign")
	params.Set("fields", insightFields)
	params.Set("time_range", string(timeRange))

	body, err := c.get(ctx, node+"/insights", params, op)
	if err != nil {
		return nil, err
	}
	insights, err := parseInsights(body)
	if err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
	}
	return insights, nil
}

// GetCampaign implementa ports.MetaReader. Devuelve una campaña puntual.
func (c *Client) GetCampaign(ctx context.Context, id string) (domain.Campaign, error) {
	const op = "meta.GetCampaign"
	if id == "" {
		return domain.Campaign{}, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("falta el id de campaña"))
	}
	params := url.Values{}
	params.Set("fields", campaignFields)

	body, err := c.get(ctx, id, params, op)
	if err != nil {
		return domain.Campaign{}, err
	}
	campaign, err := parseCampaign(body)
	if err != nil {
		return domain.Campaign{}, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
	}
	return campaign, nil
}

// UpdateCampaignStatus implementa ports.MetaWriter. Aplica el cambio de estado
// (POST irreversible) sobre la campaña real.
func (c *Client) UpdateCampaignStatus(ctx context.Context, campaignID string, status domain.CampaignStatus) error {
	const op = "meta.UpdateCampaignStatus"
	if campaignID == "" {
		return domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("falta el id de campaña"))
	}
	params := url.Values{}
	params.Set("status", string(status))

	_, err := c.post(ctx, campaignID, params, op)
	return err
}

// GetAdSets implementa ports.MetaReader. Devuelve los conjuntos de anuncios de
// una campaña con su presupuesto.
func (c *Client) GetAdSets(ctx context.Context, campaignID string) ([]domain.AdSet, error) {
	const op = "meta.GetAdSets"
	if campaignID == "" {
		return nil, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("falta el id de campaña"))
	}

	params := url.Values{}
	params.Set("fields", adSetFields)

	body, err := c.get(ctx, campaignID+"/adsets", params, op)
	if err != nil {
		return nil, err
	}
	sets, err := parseAdSets(body)
	if err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
	}
	return sets, nil
}

// GetAdSet implementa ports.MetaReader. Devuelve un conjunto puntual.
func (c *Client) GetAdSet(ctx context.Context, id string) (domain.AdSet, error) {
	const op = "meta.GetAdSet"
	if id == "" {
		return domain.AdSet{}, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("falta el id del conjunto"))
	}

	params := url.Values{}
	params.Set("fields", adSetFields)

	body, err := c.get(ctx, id, params, op)
	if err != nil {
		return domain.AdSet{}, err
	}
	set, err := parseAdSet(body)
	if err != nil {
		return domain.AdSet{}, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
	}
	return set, nil
}

// UpdateAdSetBudget implementa ports.MetaWriter. Fija el presupuesto de un
// conjunto de anuncios (POST irreversible sobre gasto real).
func (c *Client) UpdateAdSetBudget(ctx context.Context, adSetID string, budget domain.Budget) error {
	const op = "meta.UpdateAdSetBudget"

	params, err := budgetParams(budget, op)
	if err != nil {
		return err
	}
	if adSetID == "" {
		return domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("falta el id del conjunto"))
	}

	_, err = c.post(ctx, adSetID, params, op)
	return err
}

// UpdateCampaignBudget implementa ports.MetaWriter. Fija el presupuesto de una
// campaña (POST irreversible sobre gasto real).
func (c *Client) UpdateCampaignBudget(ctx context.Context, campaignID string, budget domain.Budget) error {
	const op = "meta.UpdateCampaignBudget"

	params, err := budgetParams(budget, op)
	if err != nil {
		return err
	}
	if campaignID == "" {
		return domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("falta el id de campaña"))
	}

	_, err = c.post(ctx, campaignID, params, op)
	return err
}

// budgetParams arma los parámetros del POST según el tipo de presupuesto. Manda
// sólo el campo que corresponde: mezclar los dos cambiaría la configuración de
// la entidad, no sólo el monto.
func budgetParams(budget domain.Budget, op string) (url.Values, error) {
	if !budget.Type.Valid() {
		return nil, domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("tipo de presupuesto no soportado: %q", budget.Type))
	}
	if budget.Amount.Cents <= 0 {
		return nil, domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("el presupuesto debe ser mayor a cero"))
	}

	field := "daily_budget"
	if budget.Type == domain.BudgetLifetime {
		field = "lifetime_budget"
	}
	params := url.Values{}
	params.Set(field, budget.Amount.MinorUnits())
	return params, nil
}

// GetAdInsights implementa ports.MetaReader. Devuelve el rendimiento por
// anuncio (level=ad) para el período pedido.
func (c *Client) GetAdInsights(ctx context.Context, q domain.AdQuery) ([]domain.AdInsight, error) {
	const op = "meta.GetAdInsights"

	if err := q.Range.Valid(); err != nil {
		return nil, domain.NewError(domain.KindInvalidInput, op, err)
	}

	node := c.accountID
	if q.CampaignID != "" {
		node = q.CampaignID
	}

	timeRange, err := json.Marshal(map[string]string{
		"since": q.Range.Since.Format(graphDateLayout),
		"until": q.Range.Until.Format(graphDateLayout),
	})
	if err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, err)
	}

	params := url.Values{}
	params.Set("level", "ad")
	params.Set("fields", adInsightFields)
	params.Set("time_range", string(timeRange))
	if q.Limit > 0 {
		params.Set("limit", strconv.Itoa(q.Limit))
	}

	body, err := c.get(ctx, node+"/insights", params, op)
	if err != nil {
		return nil, err
	}
	ads, err := parseAdInsights(body)
	if err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
	}
	return ads, nil
}

// breakdownParam traduce la dimensión del dominio al valor del parámetro
// breakdowns de la Graph API. La posición del anuncio no se puede pedir sola:
// Meta rechaza la combinación (action_type, platform_position) con un http 400 y
// exige acompañarla de publisher_platform.
func breakdownParam(dim domain.BreakdownDimension) string {
	if dim == domain.DimensionPlatformPosition {
		return string(domain.DimensionPublisherPlatform) + "," + string(domain.DimensionPlatformPosition)
	}
	return string(dim)
}

// GetAudienceBreakdown implementa ports.MetaReader. Segmenta el rendimiento por
// la dimensión pedida usando el parámetro breakdowns de la Graph API.
func (c *Client) GetAudienceBreakdown(ctx context.Context, q domain.AudienceQuery) (domain.AudienceBreakdown, error) {
	const op = "meta.GetAudienceBreakdown"

	if !q.Dimension.Valid() {
		return domain.AudienceBreakdown{}, domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("dimensión no soportada: %q", q.Dimension))
	}
	if err := q.Range.Valid(); err != nil {
		return domain.AudienceBreakdown{}, domain.NewError(domain.KindInvalidInput, op, err)
	}

	node := c.accountID
	if q.CampaignID != "" {
		node = q.CampaignID
	}

	timeRange, err := json.Marshal(map[string]string{
		"since": q.Range.Since.Format(graphDateLayout),
		"until": q.Range.Until.Format(graphDateLayout),
	})
	if err != nil {
		return domain.AudienceBreakdown{}, domain.NewError(domain.KindUpstream, op, err)
	}

	params := url.Values{}
	params.Set("fields", insightFields)
	params.Set("breakdowns", breakdownParam(q.Dimension))
	params.Set("time_range", string(timeRange))

	body, err := c.get(ctx, node+"/insights", params, op)
	if err != nil {
		return domain.AudienceBreakdown{}, err
	}
	segments, err := parseBreakdown(body, q.Dimension)
	if err != nil {
		return domain.AudienceBreakdown{}, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
	}
	return domain.AudienceBreakdown{
		Dimension: q.Dimension,
		Range:     q.Range,
		Segments:  segments,
	}, nil
}

// get ejecuta un GET (lectura).
func (c *Client) get(ctx context.Context, path string, params url.Values, op string) ([]byte, error) {
	return c.request(ctx, http.MethodGet, path, params, op)
}

// post ejecuta un POST (escritura).
func (c *Client) post(ctx context.Context, path string, params url.Values, op string) ([]byte, error) {
	return c.request(ctx, http.MethodPost, path, params, op)
}

// request ejecuta una solicitud con rate limiting y reintentos con backoff ante
// respuestas de rate limiting (Constitución, Principio VI).
func (c *Client) request(ctx context.Context, method, path string, params url.Values, op string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if err := c.limiter.Wait(ctx); err != nil {
			return nil, domain.NewError(domain.KindUpstream, op, err)
		}

		body, err := c.do(ctx, method, path, params, op)
		if err == nil {
			return body, nil
		}
		lastErr = err

		if domain.KindOf(err) == domain.KindRateLimited && attempt < c.maxRetries {
			select {
			case <-time.After(c.backoffFor(attempt)):
				continue
			case <-ctx.Done():
				return nil, domain.NewError(domain.KindUpstream, op, ctx.Err())
			}
		}
		return nil, err
	}
	return nil, lastErr
}

func (c *Client) do(ctx context.Context, method, path string, params url.Values, op string) ([]byte, error) {
	// El token viaja en el header Authorization, NUNCA en la query: cuando una
	// request falla, Go devuelve un *url.Error que incluye la URL completa, y ese
	// mensaje termina en los logs. Con el token en la query eso filtraba la
	// credencial (Constitución, Principio I).
	full := c.baseURL + "/" + c.apiVersion + "/" + path
	q := url.Values{}
	maps.Copy(q, params)

	// Las escrituras van en el cuerpo: una segmentación entera no entra en una
	// URL (DECISIONES.md #39).
	target, body := full+"?"+q.Encode(), io.Reader(nil)
	if method == http.MethodPost {
		target, body = full, strings.NewReader(q.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, c.sanitize(err))
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, c.sanitize(err))
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, c.sanitize(err))
	}

	if resp.StatusCode >= http.StatusBadRequest {
		var env errorEnvelope
		_ = json.Unmarshal(respBody, &env) // si no parsea, env.Error queda nil
		return nil, translateError(resp.StatusCode, env.Error, op)
	}
	return respBody, nil
}

func (c *Client) backoffFor(attempt int) time.Duration {
	// Backoff exponencial: base * 2^attempt.
	return c.backoff * (1 << attempt)
}

// sanitize limpia un error de transporte antes de que llegue a los logs. Los
// *url.Error de net/http incluyen la URL completa; le sacamos la query, que es
// donde podrían viajar credenciales o parámetros sensibles. El reemplazo final
// del token es una red de seguridad ante cualquier otra vía de filtrado
// (Constitución, Principio I: el token nunca sale en logs ni en errores).
func (c *Client) sanitize(err error) error {
	if err == nil {
		return nil
	}

	var uerr *url.Error
	if errors.As(err, &uerr) {
		// Copiamos para no mutar el error original y conservamos el tipo, así
		// Timeout() y Temporary() siguen funcionando aguas arriba.
		safe := *uerr
		if u, parseErr := url.Parse(uerr.URL); parseErr == nil {
			u.RawQuery = ""
			safe.URL = u.String()
		} else {
			safe.URL = "<url-redactada>"
		}
		err = &safe
	}

	if c.token != "" && strings.Contains(err.Error(), c.token) {
		return errors.New(strings.ReplaceAll(err.Error(), c.token, "<token-redactado>"))
	}
	return err
}
