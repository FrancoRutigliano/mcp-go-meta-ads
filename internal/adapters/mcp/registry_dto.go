package mcp

import (
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// DTOs JSON del registro: montos como número en la moneda de la cuenta.

type recDTO struct {
	ID             int64              `json:"id"`
	CreatedAt      time.Time          `json:"created_at"`
	TargetType     string             `json:"target_type"`
	TargetID       string             `json:"target_id"`
	Type           string             `json:"type"`
	Variable       string             `json:"variable_changed"`
	MainValue      string             `json:"main_value,omitempty"`
	Hypothesis     string             `json:"hypothesis"`
	ExpectedEffect string             `json:"expected_effect"`
	Baseline       map[string]float64 `json:"baseline_metrics"`
	CostEstimate   *float64           `json:"cost_estimate"`
	Status         string             `json:"status"`
	ApprovedBy     string             `json:"approved_by,omitempty"`
	ApprovedAt     *time.Time         `json:"approved_at,omitempty"`
	RejectedReason string             `json:"rejected_reason,omitempty"`
	Fingerprint    string             `json:"fingerprint"`
}

func toRecDTO(r registry.Recommendation) recDTO {
	return recDTO{
		ID: r.ID, CreatedAt: r.CreatedAt, TargetType: string(r.TargetType), TargetID: r.TargetID,
		Type: string(r.Type), Variable: string(r.Variable), MainValue: r.MainValue, Hypothesis: r.Hypothesis,
		ExpectedEffect: r.ExpectedEffect, Baseline: r.Baseline, CostEstimate: moneyPtr(r.CostEstimate),
		Status: string(r.Status), ApprovedBy: r.ApprovedBy, ApprovedAt: r.ApprovedAt,
		RejectedReason: r.RejectedReason, Fingerprint: r.Fingerprint,
	}
}

func toRecDTOs(rs []registry.Recommendation) []recDTO {
	out := make([]recDTO, 0, len(rs))
	for _, r := range rs {
		out = append(out, toRecDTO(r))
	}
	return out
}

type outcomeDTO struct {
	ID               int64              `json:"id"`
	RecommendationID int64              `json:"recommendation_id"`
	MeasuredAt       time.Time          `json:"measured_at"`
	WindowDays       int                `json:"window_days"`
	MetricsAfter     map[string]float64 `json:"metrics_after"`
	DeltaPct         map[string]float64 `json:"delta_pct"`
	Verdict          string             `json:"verdict"`
	Confidence       float64            `json:"confidence"`
}

func toOutcomeDTO(o registry.Outcome) outcomeDTO {
	return outcomeDTO{ID: o.ID, RecommendationID: o.RecommendationID, MeasuredAt: o.MeasuredAt,
		WindowDays: o.WindowDays, MetricsAfter: o.MetricsAfter, DeltaPct: o.DeltaPct,
		Verdict: string(o.Verdict), Confidence: o.Confidence}
}

type learningDTO struct {
	ID             int64     `json:"id"`
	Variable       string    `json:"variable"`
	Statement      string    `json:"statement"`
	EvidenceIDs    []int64   `json:"evidence_ids"`
	EffectPctAvg   float64   `json:"effect_pct_avg"`
	NTests         int       `json:"n_tests"`
	Confidence     float64   `json:"confidence"`
	Contradictions int       `json:"contradictions"`
	Status         string    `json:"status"`
	LastUpdated    time.Time `json:"last_updated"`
}

func toLearningDTO(l registry.Learning) learningDTO {
	return learningDTO{ID: l.ID, Variable: string(l.Variable), Statement: l.Statement, EvidenceIDs: l.EvidenceIDs,
		EffectPctAvg: l.EffectPctAvg, NTests: l.NTests, Confidence: l.Confidence,
		Contradictions: l.Contradictions, Status: string(l.Status), LastUpdated: l.LastUpdated}
}

type adStateDTO struct {
	AdID            string    `json:"ad_id"`
	State           string    `json:"state"`
	Since           time.Time `json:"since"`
	Reason          string    `json:"reason"`
	SpendSinceState float64   `json:"spend_since_state"`
}

func toAdStateDTO(s registry.AdStateRecord) adStateDTO {
	return adStateDTO{AdID: s.AdID, State: string(s.State), Since: s.Since, Reason: s.Reason,
		SpendSinceState: s.SpendSinceState.Pesos()}
}

type spendDTO struct {
	Date           string  `json:"date"`
	CapSet         bool    `json:"cap_set"`
	SpentToday     float64 `json:"spent_today"`
	DailyCap       float64 `json:"daily_cap"`
	Remaining      float64 `json:"remaining"`
	BrakeTriggered bool    `json:"brake_triggered"`
	BrakeReason    string  `json:"brake_reason,omitempty"`
}

func toSpendDTO(g registry.SpendGuard, found bool) spendDTO {
	return spendDTO{Date: g.Date, CapSet: found && g.DailyCap.Cents > 0, SpentToday: g.SpentToday.Pesos(),
		DailyCap: g.DailyCap.Pesos(), Remaining: max(0, g.DailyCap.Pesos()-g.SpentToday.Pesos()),
		BrakeTriggered: g.BrakeTriggered, BrakeReason: g.BrakeReason}
}

func moneyPtr(m *domain.Money) *float64 {
	if m == nil {
		return nil
	}
	p := m.Pesos()
	return &p
}
