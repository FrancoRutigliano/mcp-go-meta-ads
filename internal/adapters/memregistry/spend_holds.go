package memregistry

import "github.com/mashats/meta-ads-manager/internal/domain"

// heldBudgets son los presupuestos que reservó una ejecución y en qué día.
type heldBudgets struct {
	date  string
	holds []domain.BudgetHold
}

// uncounted es la parte de h que ninguna otra ejecución de ese día reserva: lo
// que hay que sumar al reservar recID, o descontar al liberarla. Se llama con
// el mutex tomado.
func (s *Store) uncounted(recID int64, h heldBudgets) domain.Money {
	var total int64
	for _, b := range h.holds {
		total += max(0, b.Amount.Cents-s.heldByOthers(recID, h.date, b.HolderID))
	}
	return domain.Money{Cents: total}
}

func (s *Store) heldByOthers(recID int64, date, holderID string) int64 {
	var highest int64
	for id, other := range s.holds {
		if id == recID || other.date != date {
			continue
		}
		for _, b := range other.holds {
			if b.HolderID == holderID {
				highest = max(highest, b.Amount.Cents)
			}
		}
	}
	return highest
}
