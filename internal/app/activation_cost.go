package app

import (
	"context"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// activation es lo que una activación puede gastar por día: el presupuesto
// diario de cada conjunto o campaña que administra la plata.
type activation struct {
	Holds []domain.BudgetHold
	// Cost es la suma de Holds; nil si no hay un monto diario que contar
	// (presupuesto total).
	Cost *domain.Money
}

func knownActivation(holds ...domain.BudgetHold) activation {
	total := domain.TotalHeld(holds)
	return activation{Holds: holds, Cost: &total}
}

// matches indica si p se armó con estos mismos presupuestos.
func (a activation) matches(p domain.Proposal) bool {
	return a.Cost != nil && p.DailyCost != nil && *a.Cost == *p.DailyCost && domain.SameHolds(a.Holds, p.Holds)
}

// budgetActivation cuenta el presupuesto b de holderID; desconocido si no es
// un presupuesto diario.
func budgetActivation(holderID string, b *domain.Budget) activation {
	if b == nil || b.Type != domain.BudgetDaily {
		return activation{}
	}
	return knownActivation(domain.BudgetHold{HolderID: holderID, Amount: b.Amount})
}

// entityActivation es lo que se reserva del tope al activar el conjunto s o un
// anuncio suyo: el presupuesto diario entero de quien administra la plata.
func entityActivation(c domain.Campaign, s domain.AdSet) activation {
	if s.ManagesOwnBudget() {
		return budgetActivation(s.ID, s.Budget)
	}
	return budgetActivation(c.ID, c.Budget)
}

// campaignActivation es lo que empieza a gastar la campaña c al activarse: su
// presupuesto o, si está repartido, el de cada conjunto activo. Los pausados
// no gastan: reservan lo suyo cuando se activan.
func campaignActivation(ctx context.Context, r ports.MetaReader, c domain.Campaign) (activation, error) {
	if c.ManagesOwnBudget() {
		return budgetActivation(c.ID, c.Budget), nil
	}
	sets, err := r.ListAdSets(ctx, domain.AdSetQuery{CampaignID: c.ID})
	if err != nil {
		return activation{}, err
	}
	var holds []domain.BudgetHold
	for _, s := range sets {
		if s.Status != domain.CampaignActive {
			continue
		}
		a := budgetActivation(s.ID, s.Budget)
		if a.Cost == nil {
			return activation{}, nil
		}
		holds = append(holds, a.Holds...)
	}
	return knownActivation(holds...), nil
}
