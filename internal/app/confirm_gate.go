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
	ErrUnknownDailyCost = errors.New("no se puede calcular cuánto gasta por día lo que se activa (tiene un presupuesto total, no diario): no se activa desde acá")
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
	case p.Kind == domain.ProposalDuplicate:
		return duplicateChange(p)
	case p.Kind == domain.ProposalNewCampaign:
		return newCampaignChange(p)
	case p.Kind == domain.ProposalCopyChange:
		return copyChange(p)
	case p.Kind == domain.ProposalNewAd:
		return newAdChange(p)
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

// Approval es lo que Franco tiene que aprobar para que confirm_action ejecute
// una propuesta: el cambio que verifican los frenos y el nivel de Meta sobre
// el que se registra la recomendación.
type Approval struct {
	Change     guards.Change
	TargetType registry.TargetType
}

// ApprovalFor arma la aprobación de una propuesta con el mismo changeFor que
// usa confirm_action, así que no puede divergir de lo que se verifica.
func ApprovalFor(p domain.Proposal) (Approval, error) {
	c, err := changeFor(p)
	if err != nil {
		return Approval{}, err
	}
	return Approval{Change: c, TargetType: approvalTarget(p)}, nil
}

// approvalTarget es el target_type de la recomendación para cada propuesta.
func approvalTarget(p domain.Proposal) registry.TargetType {
	switch p.Kind {
	case domain.ProposalNewAudience, domain.ProposalNewCampaign:
		return registry.TargetAccount
	case domain.ProposalTargeting, domain.ProposalNewAd, domain.ProposalAdSetStatus:
		return registry.TargetAdSet
	case domain.ProposalCopyChange, domain.ProposalAdStatus:
		return registry.TargetAd
	case domain.ProposalDuplicate:
		if p.Duplicate != nil && p.Duplicate.Level == domain.LevelAd {
			return registry.TargetAd
		}
		return registry.TargetAdSet
	case domain.ProposalBudget:
		if p.Level == domain.LevelAdSet {
			return registry.TargetAdSet
		}
	}
	return registry.TargetCampaign
}

// statusChange: pausar baja el gasto; activar reserva el presupuesto diario
// (una vez por día para cada conjunto o campaña que lo administra) y, si no se
// puede calcular, no se activa desde acá.
func statusChange(p domain.Proposal) (guards.Change, error) {
	c := guards.Change{TargetID: p.TargetID(), Type: registry.TypePause, Variables: []registry.Variable{registry.VariableStatus}}
	if domain.CampaignStatus(p.After) != domain.CampaignActive {
		c.ReducesSpend = true
		return c, nil
	}
	if p.DailyCost == nil {
		return guards.Change{}, domain.NewError(domain.KindInvalidInput, "app.ConfirmProposal", ErrUnknownDailyCost)
	}
	c.Type, c.Cost, c.Holds = registry.TypeActivate, *p.DailyCost, p.Holds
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

// duplicateChange: la copia nace pausada (costo 0), pero no baja el gasto:
// pasa por el tope y el freno. Copiar un anuncio a otro conjunto prueba otro
// público; copiar un conjunto escala con otro presupuesto (DECISIONES.md #41).
func duplicateChange(p domain.Proposal) (guards.Change, error) {
	if p.Duplicate == nil {
		return guards.Change{}, domain.NewError(domain.KindInvalidInput, "app.ConfirmProposal",
			fmt.Errorf("la propuesta no trae la copia"))
	}
	v := registry.VariableBudget
	if p.Duplicate.Level == domain.LevelAd {
		v = registry.VariableAudience
	}
	return guards.Change{TargetID: p.TargetID(), Type: registry.TypeDuplicate,
		MainValue: p.Duplicate.DestID, Variables: []registry.Variable{v}}, nil
}

// newCampaignChange: la campaña y su conjunto nacen pausados (costo 0), pero
// no bajan el gasto: pasan por el tope y el freno. Se aprueba por el
// presupuesto diario, el nombre y la segmentación (DECISIONES.md #43).
func newCampaignChange(p domain.Proposal) (guards.Change, error) {
	if p.NewCampaign == nil {
		return guards.Change{}, domain.NewError(domain.KindInvalidInput, "app.ConfirmProposal",
			fmt.Errorf("la propuesta no trae la campaña"))
	}
	return guards.Change{TargetID: p.TargetID(), Type: registry.TypeNewCampaign,
		MainValue: campaignRequestOf(p.NewCampaign).MainValue(), Variables: []registry.Variable{registry.VariableBudget}}, nil
}

// copyChange: cambiar el texto no gasta (costo 0) pero tampoco baja el gasto.
// Se aprueba por el texto exacto (DECISIONES.md #45).
func copyChange(p domain.Proposal) (guards.Change, error) {
	if p.CopyChange == nil {
		return guards.Change{}, domain.NewError(domain.KindInvalidInput, "app.ConfirmProposal",
			fmt.Errorf("la propuesta no trae el texto"))
	}
	return guards.Change{TargetID: p.TargetID(), Type: registry.TypeCopyChange,
		MainValue: p.CopyChange.Change.MainValue(), Variables: []registry.Variable{registry.VariableCopy}}, nil
}

// executionParams es lo que queda en executions.params.
func executionParams(p domain.Proposal, c guards.Change) map[string]any {
	return map[string]any{
		"proposal_id": p.ID, "kind": string(p.Kind), "target_id": p.TargetID(),
		"type": string(c.Type), "before": p.Before, "after": p.After, "cost_ars": c.Cost.Pesos(),
	}
}
