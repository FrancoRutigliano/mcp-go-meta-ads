package postgres

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// ClaimExecution pasa la recomendación de approved a executed y suma el costo
// al gasto del día, en una sola transacción. La fila del día se bloquea con
// FOR UPDATE para que dos ejecuciones simultáneas no pasen las dos el tope.
func (s *Store) ClaimExecution(ctx context.Context, recID int64, date string, cost domain.Money, holds ...domain.BudgetHold) error {
	const op = "postgres.ClaimExecution"
	return s.withTx(ctx, op, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE recommendations SET status = 'executed'
 WHERE id = $1 AND status = 'approved'`, recID)
		if err != nil {
			return dbErr(op, err)
		}
		n, err := affected(op, res)
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: recomendación %d", registry.ErrAlreadyExecuted, recID)
		}
		g, found, err := scanSpend(op, tx.QueryRowContext(ctx,
			`SELECT `+spendColumns+` FROM spend_guard WHERE date = $1::date FOR UPDATE`, date))
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("%w: %s", registry.ErrDailyCapMissing, date)
		}
		if len(holds) > 0 {
			if cost, err = holdBudgets(ctx, tx, op, recID, date, holds); err != nil {
				return err
			}
		}
		if err := g.Check(cost); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE spend_guard SET spent_today = spent_today + $2::numeric
 WHERE date = $1::date`, date, numeric(cost)); err != nil {
			return dbErr(op, err)
		}
		return nil
	})
}

// ReleaseExecution deshace una reserva cuando Meta rechazó el cambio.
func (s *Store) ReleaseExecution(ctx context.Context, recID int64, date string, cost domain.Money) error {
	const op = "postgres.ReleaseExecution"
	return s.withTx(ctx, op, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE recommendations SET status = 'failed'
 WHERE id = $1 AND status = 'executed'`, recID)
		if err != nil {
			return dbErr(op, err)
		}
		n, err := affected(op, res)
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: la recomendación %d no estaba reservada", registry.ErrConflict, recID)
		}
		heldDate, freed, found, err := releaseBudgets(ctx, tx, op, recID)
		if err != nil {
			return err
		}
		if found {
			date, cost = heldDate, freed
		}
		if _, err := tx.ExecContext(ctx, `UPDATE spend_guard SET spent_today = GREATEST(0, spent_today - $2::numeric)
 WHERE date = $1::date`, date, numeric(cost)); err != nil {
			return dbErr(op, err)
		}
		return nil
	})
}

// ClaimReduction pasa la recomendación de approved a executed sin tocar el
// gasto: pausar o bajar presupuesto no suman gasto y pasan con el freno activo.
func (s *Store) ClaimReduction(ctx context.Context, recID int64) error {
	const op = "postgres.ClaimReduction"
	res, err := s.db.ExecContext(ctx, `UPDATE recommendations SET status = 'executed'
 WHERE id = $1 AND status = 'approved'`, recID)
	if err != nil {
		return dbErr(op, err)
	}
	n, err := affected(op, res)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: recomendación %d", registry.ErrAlreadyExecuted, recID)
	}
	return nil
}
