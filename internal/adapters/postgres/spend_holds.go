package postgres

import (
	"context"
	"database/sql"
	"errors"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// holdBudgets anota los presupuestos que reserva recID en date y devuelve lo
// que suman a lo ya reservado ese día. El que llama tiene bloqueada la fila de
// spend_guard de date, así dos activaciones no cuentan (ni omiten) lo mismo.
func holdBudgets(ctx context.Context, tx *sql.Tx, op string, recID int64, date string, holds []domain.BudgetHold) (domain.Money, error) {
	var added int64
	for _, h := range holds {
		var held int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(amount) * 100, 0)::bigint FROM spend_holds
 WHERE date = $1::date AND holder_id = $2`, date, h.HolderID).Scan(&held); err != nil {
			return domain.Money{}, dbErr(op, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO spend_holds (recommendation_id, date, holder_id, amount)
 VALUES ($1, $2::date, $3, $4::numeric)`, recID, date, h.HolderID, numeric(h.Amount)); err != nil {
			return domain.Money{}, dbErr(op, err)
		}
		added += max(0, h.Amount.Cents-held)
	}
	return domain.Money{Cents: added}, nil
}

// releaseBudgets borra lo que reservó recID y devuelve el día y cuánto hay que
// descontar: sólo lo que ninguna otra ejecución de ese día sostiene. found es
// false si recID no reservó presupuestos.
func releaseBudgets(ctx context.Context, tx *sql.Tx, op string, recID int64) (date string, freed domain.Money, found bool, err error) {
	err = tx.QueryRowContext(ctx, `SELECT date::text FROM spend_holds WHERE recommendation_id = $1 LIMIT 1`, recID).Scan(&date)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domain.Money{}, false, nil
	}
	if err != nil {
		return "", domain.Money{}, false, dbErr(op, err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM spend_guard WHERE date = $1::date FOR UPDATE`, date); err != nil {
		return "", domain.Money{}, false, dbErr(op, err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT (SUM(GREATEST(0, mine.amount - COALESCE((
   SELECT MAX(other.amount) FROM spend_holds other
    WHERE other.date = mine.date AND other.holder_id = mine.holder_id
      AND other.recommendation_id <> mine.recommendation_id), 0))) * 100)::bigint
 FROM spend_holds mine WHERE mine.recommendation_id = $1`, recID).Scan(&freed.Cents); err != nil {
		return "", domain.Money{}, false, dbErr(op, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM spend_holds WHERE recommendation_id = $1`, recID); err != nil {
		return "", domain.Money{}, false, dbErr(op, err)
	}
	return date, freed, true, nil
}
