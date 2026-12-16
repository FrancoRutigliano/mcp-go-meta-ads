package mcp

import (
	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

// approveAsDTO es la recomendación que hay que registrar y que Franco tiene que
// aprobar para que confirm_action ejecute la propuesta. Sale de
// app.ApprovalFor, lo mismo que verifican los frenos al confirmar.
type approveAsDTO struct {
	TargetType   string   `json:"target_type"`
	TargetID     string   `json:"target_id"`
	Type         string   `json:"type"`
	Variable     string   `json:"variable_changed"`
	MainValue    string   `json:"main_value,omitempty"`
	CostEstimate *float64 `json:"cost_estimate,omitempty"`
	ProductID    string   `json:"product_id,omitempty"`
}

func toApproveAsDTO(a app.Approval) approveAsDTO {
	c := a.Change
	out := approveAsDTO{TargetType: string(a.TargetType), TargetID: c.TargetID, Type: string(c.Type),
		MainValue: c.MainValue, ProductID: c.ProductID}
	if len(c.Variables) > 0 {
		out.Variable = string(c.Variables[0])
	}
	if c.Cost.Cents > 0 {
		cost := pesos(c.Cost)
		out.CostEstimate = &cost
	}
	return out
}

func baseDetail(p domain.Proposal) map[string]any {
	d := map[string]any{"before": p.Before, "after": p.After, "active": p.Active}
	if p.Field != "" {
		d["field"] = p.Field
	}
	if p.DailyCost != nil {
		d["daily_cost"] = pesos(*p.DailyCost)
	}
	return d
}

// statusDetail es el detalle de pausar o activar.
func statusDetail(p domain.Proposal) map[string]any { return baseDetail(p) }

// budgetDetail suma montos, proyección y el rendimiento reciente.
func budgetDetail(bp app.BudgetProposal) map[string]any {
	p := bp.Proposal
	d := baseDetail(p)
	d["level"] = string(p.Level)
	if b := p.Budget; b != nil {
		d["budget_type"] = string(b.Type)
		d["amount_before"] = pesos(b.Before)
		d["amount_after"] = pesos(b.After)
		if !b.Before.IsZero() {
			d["change_pct"] = (float64(b.After.Cents)/float64(b.Before.Cents) - 1) * 100
		}
		if b.Type == domain.BudgetDaily {
			d["monthly_projection"] = pesos(domain.Money{Cents: b.After.Cents * 30})
		}
	}
	perf := map[string]any{"period": toPeriodDTO(bp.Period), "unavailable": bp.PerfErr}
	if bp.Metrics != nil {
		perf["metrics"] = toMetricsDTO(*bp.Metrics)
		perf["evaluation"] = toEvalDTO(bp.Eval)
	}
	d["performance"] = perf
	return d
}

// kindDetail es el detalle de los propose_* que no son estado ni presupuesto.
func kindDetail(p domain.Proposal) map[string]any { return baseDetail(p) }

// confirmationDTO es el resultado de confirm_action: qué se hizo y los ids que
// devolvió Meta.
type confirmationDTO struct {
	Done          bool   `json:"done"`
	ProposalID    string `json:"proposal_id"`
	Kind          string `json:"kind"`
	TargetID      string `json:"target_id"`
	TargetName    string `json:"target_name,omitempty"`
	CampaignID    string `json:"campaign_id,omitempty"`
	Before        string `json:"before"`
	After         string `json:"after"`
	ResultID      string `json:"result_id,omitempty"`
	ResultAdSetID string `json:"result_adset_id,omitempty"`
	Summary       string `json:"summary"`
}

func toConfirmationDTO(p domain.Proposal) confirmationDTO {
	base := toProposalDTO(p, nil, "")
	return confirmationDTO{Done: true, ProposalID: p.ID, Kind: string(p.Kind), TargetID: base.TargetID,
		TargetName: base.TargetName, CampaignID: p.CampaignID, Before: p.Before, After: p.After,
		ResultID: p.ResultID, ResultAdSetID: p.ResultAdSetID, Summary: formatConfirmation(p)}
}
