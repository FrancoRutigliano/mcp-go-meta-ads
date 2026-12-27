package domain

import (
	"cmp"
	"slices"
)

// BudgetHold es el presupuesto diario que una activación pone a gastar y quién
// lo administra (el conjunto o la campaña). El tope lo cuenta una sola vez por
// día para cada uno, aunque se active más de una cosa adentro
// (DECISIONES.md #66).
type BudgetHold struct {
	HolderID string // id del conjunto o de la campaña que tiene el presupuesto
	Amount   Money
}

// TotalHeld suma los presupuestos de holds.
func TotalHeld(holds []BudgetHold) Money {
	var total int64
	for _, h := range holds {
		total += h.Amount.Cents
	}
	return Money{Cents: total}
}

// SameHolds indica si a y b son los mismos presupuestos, en cualquier orden.
func SameHolds(a, b []BudgetHold) bool {
	return slices.Equal(sortedHolds(a), sortedHolds(b))
}

func sortedHolds(holds []BudgetHold) []BudgetHold {
	return slices.SortedFunc(slices.Values(holds), func(x, y BudgetHold) int {
		return cmp.Compare(x.HolderID, y.HolderID)
	})
}
