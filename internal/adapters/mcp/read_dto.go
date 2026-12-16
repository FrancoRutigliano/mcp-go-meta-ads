package mcp

import (
	"time"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

// DTOs JSON de las lecturas de Meta (DECISIONES.md #52). Montos en pesos;
// los punteros en nil son "no calculable" o "Meta no lo informa", nunca 0.

type metricsDTO struct {
	Spend            float64  `json:"spend"`
	Impressions      int64    `json:"impressions"`
	Clicks           int64    `json:"clicks"`
	Reach            int64    `json:"reach"`
	CTR              float64  `json:"ctr"`
	CPC              float64  `json:"cpc"`
	LinkClicks       int64    `json:"link_clicks"`
	LinkCTR          float64  `json:"link_ctr"`
	Frequency        float64  `json:"frequency"`
	Purchases        *int64   `json:"purchases"`
	Revenue          *float64 `json:"revenue"`
	ROAS             *float64 `json:"roas"`
	CPA              *float64 `json:"cpa"`
	LandingPageViews *int64   `json:"landing_page_views"`
	AddToCart        *int64   `json:"add_to_cart"`
	InitiateCheckout *int64   `json:"initiate_checkout"`
	OutboundClicks   *int64   `json:"outbound_clicks"`
	ThruPlays        *int64   `json:"thruplays"`
}

func toMetricsDTO(m domain.Metrics) metricsDTO {
	return metricsDTO{
		Spend: m.Spend, Impressions: m.Impressions, Clicks: m.Clicks, Reach: m.Reach,
		CTR: m.CTR, CPC: m.CPC, LinkClicks: m.LinkClicks, LinkCTR: m.LinkCTR, Frequency: m.Frequency,
		Purchases: m.Purchases, Revenue: m.Revenue, ROAS: m.ROAS, CPA: m.CPA,
		LandingPageViews: m.LandingPageViews, AddToCart: m.AddToCart, InitiateCheckout: m.InitiateCheckout,
		OutboundClicks: m.OutboundClicks, ThruPlays: m.ThruPlays,
	}
}

// evalDTO es la evaluación contra los umbrales: cumple, atencion, no_cumple,
// sin_datos o no_aplica por métrica, según el objetivo de la campaña.
type evalDTO struct {
	Objective        string   `json:"objective"`
	ROAS             string   `json:"roas"`
	CPA              string   `json:"cpa"`
	LinkCTR          string   `json:"link_ctr"`
	Frequency        string   `json:"frequency"`
	TicketUsed       float64  `json:"ticket_used,omitempty"`
	Insufficient     bool     `json:"insufficient_data"`
	CostPerLinkClick *float64 `json:"cost_per_link_click,omitempty"`
	CPM              *float64 `json:"cpm,omitempty"`
}

func toEvalDTO(e app.Evaluation) evalDTO {
	return evalDTO{
		Objective: string(e.Objective), ROAS: string(e.ROAS), CPA: string(e.CPA),
		LinkCTR: string(e.LinkCTR), Frequency: string(e.Frequency), TicketUsed: e.TicketUsed,
		Insufficient: e.Insufficient, CostPerLinkClick: e.CostPerLinkClick, CPM: e.CPM,
	}
}

type budgetDTO struct {
	Type   string  `json:"type"`
	Amount float64 `json:"amount"`
}

func toBudgetDTO(b *domain.Budget) *budgetDTO {
	if b == nil {
		return nil
	}
	return &budgetDTO{Type: string(b.Type), Amount: pesos(b.Amount)}
}

type campaignDTO struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Status    string     `json:"status"`
	Objective string     `json:"objective"`
	Budget    *budgetDTO `json:"budget"`
}

func toCampaignDTOs(cs []domain.Campaign) []campaignDTO {
	out := make([]campaignDTO, 0, len(cs))
	for _, c := range cs {
		out = append(out, campaignDTO{ID: c.ID, Name: c.Name, Status: string(c.Status),
			Objective: c.Objective, Budget: toBudgetDTO(c.Budget)})
	}
	return out
}

type insightDTO struct {
	CampaignID   string     `json:"campaign_id"`
	CampaignName string     `json:"campaign_name"`
	Metrics      metricsDTO `json:"metrics"`
	Evaluation   evalDTO    `json:"evaluation"`
}

func toInsightDTOs(rs []app.CampaignInsight) []insightDTO {
	out := make([]insightDTO, 0, len(rs))
	for _, r := range rs {
		out = append(out, insightDTO{CampaignID: r.Insight.CampaignID, CampaignName: r.Insight.CampaignName,
			Metrics: toMetricsDTO(r.Insight.Metrics), Evaluation: toEvalDTO(r.Eval)})
	}
	return out
}

type rankingsDTO struct {
	Quality    string `json:"quality"`
	Engagement string `json:"engagement"`
	Conversion string `json:"conversion"`
}

type adReportDTO struct {
	AdID         string      `json:"ad_id"`
	AdName       string      `json:"ad_name"`
	CampaignID   string      `json:"campaign_id"`
	CampaignName string      `json:"campaign_name"`
	Metrics      metricsDTO  `json:"metrics"`
	Evaluation   evalDTO     `json:"evaluation"`
	Rankings     rankingsDTO `json:"rankings"`
}

func toAdReportDTOs(rs []app.AdReport) []adReportDTO {
	out := make([]adReportDTO, 0, len(rs))
	for _, r := range rs {
		rk := r.Ad.Rankings
		out = append(out, adReportDTO{AdID: r.Ad.AdID, AdName: r.Ad.AdName, CampaignID: r.Ad.CampaignID,
			CampaignName: r.Ad.CampaignName, Metrics: toMetricsDTO(r.Ad.Metrics), Evaluation: toEvalDTO(r.Eval),
			Rankings: rankingsDTO{Quality: string(rk.Quality), Engagement: string(rk.Engagement),
				Conversion: string(rk.Conversion)}})
	}
	return out
}

type funnelStepDTO struct {
	Name  string `json:"name"`
	Count *int64 `json:"count"` // nil: el píxel no registra este paso
	// RetentionPct es qué parte del paso conocido anterior llegó a este.
	RetentionPct *float64 `json:"retention_pct,omitempty"`
}

type funnelLeakDTO struct {
	From    string  `json:"from"`
	To      string  `json:"to"`
	LostPct float64 `json:"lost_pct"`
	Hint    string  `json:"hint,omitempty"`
}

type funnelDTO struct {
	CampaignID   string          `json:"campaign_id"`
	CampaignName string          `json:"campaign_name"`
	AnyActivity  bool            `json:"any_activity"`
	Steps        []funnelStepDTO `json:"steps"`
	Leak         *funnelLeakDTO  `json:"biggest_leak"`
	PixelGaps    bool            `json:"pixel_gaps"`
}

func toFunnelDTOs(fs []app.CampaignFunnel) []funnelDTO {
	out := make([]funnelDTO, 0, len(fs))
	for _, f := range fs {
		d := funnelDTO{CampaignID: f.CampaignID, CampaignName: f.CampaignName,
			AnyActivity: f.AnyActivity, Steps: funnelSteps(f.Steps), PixelGaps: f.PixelGaps}
		if f.HasLeak {
			d.Leak = &funnelLeakDTO{From: f.LeakFrom, To: f.LeakTo, LostPct: f.LeakPct, Hint: leakHint(f.LeakTo)}
		}
		out = append(out, d)
	}
	return out
}

func funnelSteps(steps []app.FunnelStep) []funnelStepDTO {
	out := make([]funnelStepDTO, 0, len(steps))
	var prev *int64
	for _, s := range steps {
		if !s.Known {
			out = append(out, funnelStepDTO{Name: s.Name})
			continue
		}
		count := s.Count
		step := funnelStepDTO{Name: s.Name, Count: &count}
		// Sin paso anterior, o con 0 en el anterior, la retención no se calcula.
		if prev != nil && *prev > 0 {
			ret := float64(count) / float64(*prev) * 100
			step.RetentionPct = &ret
		}
		out = append(out, step)
		prev = &count
	}
	return out
}

type segmentDTO struct {
	Label      string     `json:"label"`
	Metrics    metricsDTO `json:"metrics"`
	Evaluation evalDTO    `json:"evaluation"`
}

func toSegmentDTOs(ss []app.EvaluatedSegment) []segmentDTO {
	out := make([]segmentDTO, 0, len(ss))
	for _, s := range ss {
		out = append(out, segmentDTO{Label: s.Label, Metrics: toMetricsDTO(s.Metrics), Evaluation: toEvalDTO(s.Eval)})
	}
	return out
}

type learningInfoDTO struct {
	Status              string     `json:"status"`
	Conversions         int64      `json:"conversions"`
	LastSignificantEdit *time.Time `json:"last_significant_edit"`
}

type deliveryDTO struct {
	EffectiveStatus  string          `json:"effective_status"`
	Learning         learningInfoDTO `json:"learning"`
	BidStrategy      string          `json:"bid_strategy"`
	OptimizationGoal string          `json:"optimization_goal"`
	BillingEvent     string          `json:"billing_event"`
}

type adSetDTO struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Status     string       `json:"status"`
	CampaignID string       `json:"campaign_id"`
	Budget     *budgetDTO   `json:"budget"`
	Delivery   *deliveryDTO `json:"delivery,omitempty"`
}

func toDeliveryDTO(s domain.AdSet) *deliveryDTO {
	l := learningInfoDTO{Status: string(s.Learning.Status), Conversions: s.Learning.Conversions}
	if !s.Learning.LastSignificantEdit.IsZero() {
		t := s.Learning.LastSignificantEdit
		l.LastSignificantEdit = &t
	}
	return &deliveryDTO{EffectiveStatus: s.EffectiveStatus, Learning: l,
		BidStrategy: s.Delivery.BidStrategy, OptimizationGoal: s.Delivery.OptimizationGoal,
		BillingEvent: s.Delivery.BillingEvent}
}

func toAdSetDTO(s domain.AdSet) adSetDTO {
	return adSetDTO{ID: s.ID, Name: s.Name, Status: string(s.Status), CampaignID: s.CampaignID,
		Budget: toBudgetDTO(s.Budget), Delivery: toDeliveryDTO(s)}
}

type budgetsDTO struct {
	CampaignID   string     `json:"campaign_id"`
	CampaignName string     `json:"campaign_name"`
	Level        string     `json:"level"`
	Campaign     *budgetDTO `json:"campaign_budget"`
	AdSets       []adSetDTO `json:"adsets"`
	TotalDaily   float64    `json:"total_daily"`
	// MonthlyProjection es el gasto diario comprometido por 30 días.
	MonthlyProjection float64 `json:"monthly_projection"`
}

func toBudgetsDTO(ov app.BudgetOverview) budgetsDTO {
	sets := make([]adSetDTO, 0, len(ov.AdSets))
	for _, s := range ov.AdSets {
		sets = append(sets, toAdSetDTO(s))
	}
	return budgetsDTO{CampaignID: ov.CampaignID, CampaignName: ov.CampaignName, Level: string(ov.Level),
		Campaign: toBudgetDTO(ov.Campaign), AdSets: sets, TotalDaily: pesos(ov.TotalDaily),
		MonthlyProjection: pesos(domain.Money{Cents: ov.TotalDaily.Cents * 30})}
}

type adSetReportDTO struct {
	AdSetID      string       `json:"adset_id"`
	AdSetName    string       `json:"adset_name"`
	CampaignID   string       `json:"campaign_id"`
	CampaignName string       `json:"campaign_name"`
	Delivery     *deliveryDTO `json:"delivery"` // nil: no se pudo leer o el conjunto no está vigente
	Metrics      metricsDTO   `json:"metrics"`
	Evaluation   evalDTO      `json:"evaluation"`
}

type adSetPerformanceDTO struct {
	Period            periodDTO        `json:"period"`
	ConfigUnavailable bool             `json:"config_unavailable"`
	AdSets            []adSetReportDTO `json:"adsets"`
}

func toAdSetPerformanceDTO(p app.AdSetPerformance) adSetPerformanceDTO {
	out := make([]adSetReportDTO, 0, len(p.Reports))
	for _, r := range p.Reports {
		d := adSetReportDTO{AdSetID: r.Insight.AdSetID, AdSetName: r.Insight.AdSetName,
			CampaignID: r.Insight.CampaignID, CampaignName: r.Insight.CampaignName,
			Metrics: toMetricsDTO(r.Insight.Metrics), Evaluation: toEvalDTO(r.Eval)}
		if r.AdSet != nil {
			d.Delivery = toDeliveryDTO(*r.AdSet)
		}
		out = append(out, d)
	}
	return adSetPerformanceDTO{Period: toPeriodDTO(p.Range), ConfigUnavailable: p.ConfigUnavailable, AdSets: out}
}

type dayDTO struct {
	Date             string   `json:"date"`
	Spend            float64  `json:"spend"`
	Impressions      int64    `json:"impressions"`
	LinkClicks       int64    `json:"link_clicks"`
	CostPerLinkClick *float64 `json:"cost_per_link_click"`
	Purchases        *int64   `json:"purchases"`
}

type fluctuationDTO struct {
	From            string  `json:"from"`
	To              string  `json:"to"`
	Days            int     `json:"days"`
	Direction       string  `json:"direction"`
	AvgDeviationPct float64 `json:"avg_deviation_pct"`
}

type entityTrendDTO struct {
	EntityID     string           `json:"entity_id"`
	EntityName   string           `json:"entity_name"`
	TotalSpend   float64          `json:"total_spend"`
	Baseline     *float64         `json:"baseline_cost_per_link_click"`
	Days         []dayDTO         `json:"days"`
	Fluctuations []fluctuationDTO `json:"fluctuations"`
}

type dailyTrendDTO struct {
	Level     string           `json:"level"`
	Period    periodDTO        `json:"period"`
	Truncated bool             `json:"truncated"`
	Entities  []entityTrendDTO `json:"entities"`
}

func toDailyTrendDTO(t app.DailyTrend) dailyTrendDTO {
	ents := make([]entityTrendDTO, 0, len(t.Entities))
	for _, e := range t.Entities {
		d := entityTrendDTO{EntityID: e.EntityID, EntityName: e.EntityName, TotalSpend: e.TotalSpend,
			Days: toDayDTOs(e.Days), Fluctuations: toFluctuationDTOs(e.Fluctuations)}
		if e.HasBaseline {
			b := e.Baseline
			d.Baseline = &b
		}
		ents = append(ents, d)
	}
	return dailyTrendDTO{Level: string(t.Level), Period: toPeriodDTO(t.Range), Truncated: t.Truncated, Entities: ents}
}

func toDayDTOs(ps []domain.DailyPoint) []dayDTO {
	out := make([]dayDTO, 0, len(ps))
	for _, p := range ps {
		d := dayDTO{Date: p.Date.Format(dateLayout), Spend: p.Metrics.Spend, Impressions: p.Metrics.Impressions,
			LinkClicks: p.Metrics.LinkClicks, Purchases: p.Metrics.Purchases}
		if p.Metrics.LinkClicks > 0 {
			c := p.Metrics.Spend / float64(p.Metrics.LinkClicks)
			d.CostPerLinkClick = &c
		}
		out = append(out, d)
	}
	return out
}

func toFluctuationDTOs(fs []app.Fluctuation) []fluctuationDTO {
	out := make([]fluctuationDTO, 0, len(fs))
	for _, f := range fs {
		out = append(out, fluctuationDTO{From: f.From.Format(dateLayout), To: f.To.Format(dateLayout),
			Days: f.Days, Direction: string(f.Direction), AvgDeviationPct: f.AvgDeviationPct})
	}
	return out
}
