package meta

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// dataEnvelope es el sobre estándar { "data": [...] } de la Graph API.
type dataEnvelope[T any] struct {
	Data []T `json:"data"`
}

type rawCampaign struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Objective string `json:"objective"`

	// Presupuesto a nivel campaña (feature 010). Vienen como string en unidades
	// menores. Ausentes o en "0" significan que la plata se administra en los
	// conjuntos de anuncios.
	DailyBudget    string `json:"daily_budget"`
	LifetimeBudget string `json:"lifetime_budget"`
}

// toCampaign convierte la representación cruda en la entidad del dominio,
// resolviendo dónde vive el presupuesto.
func (rc rawCampaign) toCampaign() (domain.Campaign, error) {
	budget, err := parseBudget(rc.DailyBudget, rc.LifetimeBudget)
	if err != nil {
		return domain.Campaign{}, err
	}
	return domain.Campaign{
		ID:        rc.ID,
		Name:      rc.Name,
		Status:    domain.CampaignStatus(rc.Status),
		Objective: rc.Objective,
		Budget:    budget,
	}, nil
}

type rawAdSet struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Status         string `json:"status"`
	CampaignID     string `json:"campaign_id"`
	DailyBudget    string `json:"daily_budget"`
	LifetimeBudget string `json:"lifetime_budget"`

	// Entrega y aprendizaje (sólo vienen si se piden en fields).
	EffectiveStatus   string            `json:"effective_status"`
	BidStrategy       string            `json:"bid_strategy"`
	OptimizationGoal  string            `json:"optimization_goal"`
	BillingEvent      string            `json:"billing_event"`
	LearningStageInfo *rawLearningStage `json:"learning_stage_info"`
}

// rawLearningStage es learning_stage_info. Meta omite status en conjuntos
// pausados y en muchos viejos: ausente es "sin dato", no "salió".
type rawLearningStage struct {
	Status        string  `json:"status"`
	Conversions   flexInt `json:"conversions"`
	LastSigEditTS flexInt `json:"last_sig_edit_ts"`
}

// flexInt acepta un entero que la Graph API a veces manda como número, como
// string o con notación decimal. Un valor ilegible es error, no un cero silencioso.
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		*f = flexInt(v)
		return nil
	}
	// Meta a veces serializa enteros como "12.0" o 1.7e9.
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("entero ilegible: %q", s)
	}
	*f = flexInt(int64(v))
	return nil
}

func (ra rawAdSet) toAdSet() (domain.AdSet, error) {
	budget, err := parseBudget(ra.DailyBudget, ra.LifetimeBudget)
	if err != nil {
		return domain.AdSet{}, err
	}
	return domain.AdSet{
		ID:              ra.ID,
		Name:            ra.Name,
		Status:          domain.AdSetStatus(ra.Status),
		CampaignID:      ra.CampaignID,
		Budget:          budget,
		EffectiveStatus: ra.EffectiveStatus,
		Learning:        ra.LearningStageInfo.toLearning(),
		Delivery: domain.DeliveryConfig{
			BidStrategy:      ra.BidStrategy,
			OptimizationGoal: ra.OptimizationGoal,
			BillingEvent:     ra.BillingEvent,
		},
	}, nil
}

func (rl *rawLearningStage) toLearning() domain.LearningInfo {
	if rl == nil {
		return domain.LearningInfo{}
	}
	info := domain.LearningInfo{
		Status:      domain.LearningStatus(rl.Status),
		Conversions: int64(rl.Conversions),
	}
	if rl.LastSigEditTS > 0 {
		info.LastSignificantEdit = time.Unix(int64(rl.LastSigEditTS), 0).UTC()
	}
	return info
}

// parseAdSets convierte el JSON de conjuntos de anuncios en entidades del dominio.
func parseAdSets(body []byte) ([]domain.AdSet, error) {
	var env dataEnvelope[rawAdSet]
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, err
	}
	out := make([]domain.AdSet, 0, len(env.Data))
	for _, ra := range env.Data {
		set, err := ra.toAdSet()
		if err != nil {
			return nil, err
		}
		out = append(out, set)
	}
	return out, nil
}

// parseAdSet convierte el JSON de un conjunto puntual (objeto suelto).
func parseAdSet(body []byte) (domain.AdSet, error) {
	var ra rawAdSet
	if err := json.Unmarshal(body, &ra); err != nil {
		return domain.AdSet{}, err
	}
	return ra.toAdSet()
}

// parseBudget interpreta el par de campos de presupuesto de Meta. Devuelve nil
// cuando ninguno tiene valor útil: eso significa que el presupuesto se
// administra en otro nivel, no que sea cero.
//
// Un monto presente pero ilegible es un error, nunca un cero silencioso
// (Constitución, Principio V).
func parseBudget(daily, lifetime string) (*domain.Budget, error) {
	for _, candidate := range []struct {
		raw string
		typ domain.BudgetType
	}{
		{raw: daily, typ: domain.BudgetDaily},
		{raw: lifetime, typ: domain.BudgetLifetime},
	} {
		if strings.TrimSpace(candidate.raw) == "" {
			continue
		}
		amount, err := domain.ParseMoneyMinorUnits(candidate.raw)
		if err != nil {
			return nil, err
		}
		if amount.IsZero() {
			continue
		}
		return &domain.Budget{Type: candidate.typ, Amount: amount}, nil
	}
	return nil, nil
}

// actionValue es el objeto que Meta usa dentro de arrays como actions,
// action_values, cost_per_action_type y purchase_roas.
type actionValue struct {
	ActionType string `json:"action_type"`
	Value      string `json:"value"`
}

type rawInsight struct {
	AdID         string `json:"ad_id"`
	AdName       string `json:"ad_name"`
	AdSetID      string `json:"adset_id"`
	AdSetName    string `json:"adset_name"`
	CampaignID   string `json:"campaign_id"`
	CampaignName string `json:"campaign_name"`
	Spend        string `json:"spend"`
	Impressions  string `json:"impressions"`
	Clicks       string `json:"clicks"`
	Reach        string `json:"reach"`
	CTR          string `json:"ctr"`
	CPC          string `json:"cpc"`
	DateStart    string `json:"date_start"`
	DateStop     string `json:"date_stop"`

	// Conversión / enlace / entrega (feature 002).
	Frequency          string        `json:"frequency"`
	InlineLinkClicks   string        `json:"inline_link_clicks"`
	InlineLinkClickCTR string        `json:"inline_link_click_ctr"`
	PurchaseROAS       []actionValue `json:"purchase_roas"`
	Actions            []actionValue `json:"actions"`
	ActionValues       []actionValue `json:"action_values"`
	CostPerActionType  []actionValue `json:"cost_per_action_type"`

	// Métricas extra: arrays con un único action_type cada uno.
	OutboundClicks []actionValue `json:"outbound_clicks"`
	ThruPlays      []actionValue `json:"video_thruplay_watched_actions"`

	// Diagnósticos de relevancia (sólo a nivel anuncio).
	QualityRanking        string `json:"quality_ranking"`
	EngagementRateRanking string `json:"engagement_rate_ranking"`
	ConversionRateRanking string `json:"conversion_rate_ranking"`

	// Claves de segmento (presentes según el breakdown pedido).
	Age               string `json:"age"`
	Gender            string `json:"gender"`
	Region            string `json:"region"`
	PublisherPlatform string `json:"publisher_platform"`
	PlatformPosition  string `json:"platform_position"`
}

const graphDateLayout = "2006-01-02"

// Listas de action_type por etapa, en orden de prioridad. Se toma el primero
// presente para evitar doble conteo entre variantes (omni / pixel / onsite).
var (
	purchaseActionTypes = []string{
		"purchase",
		"omni_purchase",
		"offsite_conversion.fb_pixel_purchase",
		"onsite_web_purchase",
		"onsite_web_app_purchase",
	}
	landingPageViewTypes = []string{
		"landing_page_view",
		"omni_landing_page_view",
	}
	addToCartTypes = []string{
		"add_to_cart",
		"omni_add_to_cart",
		"offsite_conversion.fb_pixel_add_to_cart",
		"onsite_web_add_to_cart",
	}
	initiateCheckoutTypes = []string{
		"initiate_checkout",
		"omni_initiated_checkout",
		"offsite_conversion.fb_pixel_initiate_checkout",
		"onsite_web_initiate_checkout",
	}
	outboundClickTypes = []string{"outbound_click"}
	thruPlayTypes      = []string{"video_view"}
)

// parseCampaigns convierte el JSON de campañas en entidades del dominio.
func parseCampaigns(body []byte) ([]domain.Campaign, error) {
	var env dataEnvelope[rawCampaign]
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, err
	}
	out := make([]domain.Campaign, 0, len(env.Data))
	for _, rc := range env.Data {
		c, err := rc.toCampaign()
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// parseCampaign convierte el JSON de una campaña puntual (objeto suelto, sin
// sobre "data") en una entidad del dominio.
func parseCampaign(body []byte) (domain.Campaign, error) {
	var rc rawCampaign
	if err := json.Unmarshal(body, &rc); err != nil {
		return domain.Campaign{}, err
	}
	return rc.toCampaign()
}

// parseInsights convierte el JSON de insights (nivel campaña) en entidades.
func parseInsights(body []byte) ([]domain.Insight, error) {
	var env dataEnvelope[rawInsight]
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, err
	}
	out := make([]domain.Insight, 0, len(env.Data))
	for _, ri := range env.Data {
		out = append(out, domain.Insight{
			CampaignID:   ri.CampaignID,
			CampaignName: ri.CampaignName,
			Range: domain.DateRange{
				Since: parseDate(ri.DateStart),
				Until: parseDate(ri.DateStop),
			},
			Metrics: metricsFrom(ri),
		})
	}
	return out, nil
}

// parseAdInsights convierte el JSON de insights a nivel anuncio en entidades.
func parseAdInsights(body []byte) ([]domain.AdInsight, error) {
	var env dataEnvelope[rawInsight]
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, err
	}
	out := make([]domain.AdInsight, 0, len(env.Data))
	for _, ri := range env.Data {
		out = append(out, domain.AdInsight{
			AdID:         ri.AdID,
			AdName:       ri.AdName,
			CampaignID:   ri.CampaignID,
			CampaignName: ri.CampaignName,
			Range: domain.DateRange{
				Since: parseDate(ri.DateStart),
				Until: parseDate(ri.DateStop),
			},
			Metrics: metricsFrom(ri),
			Rankings: domain.AdRankings{
				Quality:    domain.Ranking(ri.QualityRanking),
				Engagement: domain.Ranking(ri.EngagementRateRanking),
				Conversion: domain.Ranking(ri.ConversionRateRanking),
			},
		})
	}
	return out, nil
}

// parseBreakdown convierte el JSON de insights segmentados en segmentos del
// dominio, tomando la etiqueta del campo correspondiente a la dimensión.
func parseBreakdown(body []byte, dim domain.BreakdownDimension) ([]domain.AudienceSegment, error) {
	var env dataEnvelope[rawInsight]
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, err
	}
	out := make([]domain.AudienceSegment, 0, len(env.Data))
	for _, ri := range env.Data {
		out = append(out, domain.AudienceSegment{
			Label:   segmentLabel(ri, dim),
			Metrics: metricsFrom(ri),
		})
	}
	return out, nil
}

// metricsFrom mapea una fila de insight a las métricas del dominio. Las métricas
// de conversión sólo se setean si Meta devolvió el dato (nil = no calculable,
// Principio IX): nunca se fuerza un 0.
func metricsFrom(ri rawInsight) domain.Metrics {
	m := domain.Metrics{
		Spend:       atof(ri.Spend),
		Impressions: atoi(ri.Impressions),
		Clicks:      atoi(ri.Clicks),
		Reach:       atoi(ri.Reach),
		CTR:         atof(ri.CTR),
		CPC:         atof(ri.CPC),
		LinkClicks:  atoi(ri.InlineLinkClicks),
		LinkCTR:     atof(ri.InlineLinkClickCTR),
		Frequency:   atof(ri.Frequency),
	}

	if v, ok := findAction(ri.Actions, purchaseActionTypes); ok {
		n := int64(v)
		m.Purchases = &n
	}
	if v, ok := findAction(ri.ActionValues, purchaseActionTypes); ok {
		m.Revenue = &v
	}
	if v, ok := findAction(ri.PurchaseROAS, purchaseActionTypes); ok {
		m.ROAS = &v
	}
	if v, ok := findAction(ri.CostPerActionType, purchaseActionTypes); ok {
		m.CPA = &v
	}
	if v, ok := findAction(ri.Actions, landingPageViewTypes); ok {
		n := int64(v)
		m.LandingPageViews = &n
	}
	if v, ok := findAction(ri.Actions, addToCartTypes); ok {
		n := int64(v)
		m.AddToCart = &n
	}
	m.InitiateCheckout = countOf(ri.Actions, initiateCheckoutTypes)
	m.OutboundClicks = countOf(ri.OutboundClicks, outboundClickTypes)
	m.ThruPlays = countOf(ri.ThruPlays, thruPlayTypes)
	return m
}

// countOf devuelve el conteo del primer action_type presente, o nil si Meta no
// lo informó (Principio IX: ausente no es cero).
func countOf(list []actionValue, types []string) *int64 {
	v, ok := findAction(list, types)
	if !ok {
		return nil
	}
	n := int64(v)
	return &n
}

// findAction devuelve el valor del primer action_type presente según la lista de
// prioridad. ok=false si ninguno aparece.
func findAction(list []actionValue, types []string) (float64, bool) {
	for _, want := range types {
		for _, av := range list {
			if av.ActionType == want {
				return atof(av.Value), true
			}
		}
	}
	return 0, false
}

func segmentLabel(ri rawInsight, dim domain.BreakdownDimension) string {
	switch dim {
	case domain.DimensionAge:
		return ri.Age
	case domain.DimensionGender:
		return ri.Gender
	case domain.DimensionRegion:
		return ri.Region
	case domain.DimensionPublisherPlatform:
		return ri.PublisherPlatform
	case domain.DimensionPlatformPosition:
		// La posición viene siempre acompañada de la plataforma (Meta lo exige), y
		// sola es ambigua: "reels" existe en Facebook y en Instagram.
		if ri.PublisherPlatform != "" && ri.PlatformPosition != "" {
			return ri.PublisherPlatform + " / " + ri.PlatformPosition
		}
		return ri.PlatformPosition
	default:
		return ""
	}
}

// rangeOf devuelve el período informado por una fila de insights.
func rangeOf(ri rawInsight) domain.DateRange {
	return domain.DateRange{Since: parseDate(ri.DateStart), Until: parseDate(ri.DateStop)}
}

func atof(s string) float64 {
	if s == "" {
		return 0
	}
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func atoi(s string) int64 {
	if s == "" {
		return 0
	}
	v, _ := strconv.ParseInt(s, 10, 64)
	return v
}

func parseDate(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(graphDateLayout, s)
	if err != nil {
		return time.Time{}
	}
	return t
}
