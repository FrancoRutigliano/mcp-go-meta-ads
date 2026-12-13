package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/mashats/meta-ads-manager/internal/app/guards"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// ExecutionGate son los frenos que autorizan una escritura en Meta
// (docs/ORQUESTACION.md, sección 5.2). Lo implementa *guards.Guards.
type ExecutionGate interface {
	Authorize(ctx context.Context, recommendationID int64, c guards.Change) (registry.Recommendation, error)
	Release(ctx context.Context, rec registry.Recommendation, cost domain.Money) error
	LogExecution(ctx context.Context, recommendationID *int64, tool string, params, result any, callErr error)
}

var (
	// ErrRegistryOff: sin registro no hay aprobaciones que verificar, así que
	// no se ejecuta nada (DECISIONES.md #26).
	ErrRegistryOff = errors.New("el registro está apagado (falta DATABASE_URL): no se ejecuta ningún cambio")
	// ErrUnknownDailyCost: no se sabe cuánto va a gastar por día una activación.
	ErrUnknownDailyCost = errors.New("no se puede calcular cuánto gasta por día lo que se activa (presupuesto total, o repartido entre conjuntos): no se activa desde acá")
)

const confirmTool = "confirm_action"

// changeFor traduce una propuesta al cambio que comparan los frenos.
func changeFor(p domain.Proposal) (guards.Change, error) {
	const op = "app.ConfirmProposal"
	switch {
	case p.Kind.IsStatusChange():
		return statusChange(p)
	case p.Kind == domain.ProposalNewAudience:
		return audienceChange(p)
	case p.Kind == domain.ProposalTargeting:
		return targetingChange(p)
	case p.Kind == domain.ProposalBudget:
		if p.Budget == nil {
			return guards.Change{}, domain.NewError(domain.KindInvalidInput, op,
				fmt.Errorf("la propuesta de presupuesto no trae el cambio calculado"))
		}
		c := guards.Change{TargetID: p.TargetID(), Type: registry.TypeBudgetDown,
			MainValue: registry.BudgetMainValue(p.Budget.After), Variables: []registry.Variable{registry.VariableBudget}}
		if increase := p.Budget.After.Cents - p.Budget.Before.Cents; increase > 0 {
			c.Type, c.Cost = registry.TypeBudgetUp, domain.Money{Cents: increase}
		} else {
			c.ReducesSpend = true
		}
		return c, nil
	default:
		return guards.Change{}, domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("tipo de propuesta no soportado: %q", p.Kind))
	}
}

// statusChange: pausar baja el gasto; activar reserva el presupuesto diario y,
// si no se puede calcular, no se activa desde acá.
func statusChange(p domain.Proposal) (guards.Change, error) {
	c := guards.Change{TargetID: p.TargetID(), Type: registry.TypePause, Variables: []registry.Variable{registry.VariableStatus}}
	if domain.CampaignStatus(p.After) != domain.CampaignActive {
		c.ReducesSpend = true
		return c, nil
	}
	if p.DailyCost == nil {
		return guards.Change{}, domain.NewError(domain.KindInvalidInput, "app.ConfirmProposal", ErrUnknownDailyCost)
	}
	c.Type, c.Cost = registry.TypeActivate, *p.DailyCost
	return c, nil
}

// audienceChange: crear un público no gasta (costo 0), pero no es una baja de
// gasto: pasa por el tope y el freno como cualquier cambio (DECISIONES.md #38).
func audienceChange(p domain.Proposal) (guards.Change, error) {
	if p.Audience == nil {
		return guards.Change{}, domain.NewError(domain.KindInvalidInput, "app.ConfirmProposal",
			fmt.Errorf("la propuesta no trae el público"))
	}
	return guards.Change{TargetID: p.TargetID(), Type: registry.TypeNewAudience,
		MainValue: p.Audience.Spec.Canonical(), Variables: []registry.Variable{registry.VariableAudience}}, nil
}

// targetingChange: cambiar la segmentación no suma presupuesto (costo 0) y
// pasa por el tope y el freno como cualquier cambio (DECISIONES.md #39).
func targetingChange(p domain.Proposal) (guards.Change, error) {
	if p.Targeting == nil {
		return guards.Change{}, domain.NewError(domain.KindInvalidInput, "app.ConfirmProposal",
			fmt.Errorf("la propuesta no trae el cambio de segmentación"))
	}
	return guards.Change{TargetID: p.TargetID(), Type: registry.TypeAudienceChange,
		MainValue: p.Targeting.Change.Canonical(), Variables: []registry.Variable{registry.VariableAudience}}, nil
}

// executionParams es lo que queda en executions.params.
func executionParams(p domain.Proposal, c guards.Change) map[string]any {
	return map[string]any{
		"proposal_id": p.ID, "kind": string(p.Kind), "target_id": p.TargetID(),
		"type": string(c.Type), "before": p.Before, "after": p.After, "cost_ars": c.Cost.Pesos(),
	}
}
