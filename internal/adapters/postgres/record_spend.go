package postgres

import (
	"context"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// RecordSpend guarda el gasto del día leído de Meta sin bajar nunca el gasto
// comprometido por ejecuciones (DECISIONES.md #20). Sin fila del día ni día
// anterior, no hay tope: devuelve found=false.
func (s *Store) RecordSpend(ctx context.Context, date string, spent domain.Money) (registry.SpendGuard, bool, error) {
	if _, found, err := s.EnsureSpendGuard(ctx, date); err != nil || !found {
		return registry.SpendGuard{}, found, err
	}
	row := s.db.QueryRowContext(ctx, `UPDATE spend_guard SET spent_today = GREATEST(spent_today, $2::numeric)
 WHERE date = $1::date RETURNING `+spendColumns, date, numeric(spent))
	return scanSpend("postgres.RecordSpend", row)
}
