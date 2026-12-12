package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// RecordOutcome guarda la medición y pasa la recomendación a measured en una
// sola transacción: o quedan las dos cosas, o ninguna.
func (s *Store) RecordOutcome(ctx context.Context, o registry.Outcome) (registry.Outcome, error) {
	const op = "postgres.RecordOutcome"
	after, err := json.Marshal(o.MetricsAfter)
	if err != nil {
		return registry.Outcome{}, dbErr(op, err)
	}
	delta, err := json.Marshal(o.DeltaPct)
	if err != nil {
		return registry.Outcome{}, dbErr(op, err)
	}
	out := o
	err = s.withTx(ctx, op, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE recommendations SET status = 'measured'
 WHERE id = $1 AND status = 'executed'`, o.RecommendationID)
		if err != nil {
			return dbErr(op, err)
		}
		n, err := affected(op, res)
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: la recomendación %d ya no está ejecutada", registry.ErrConflict, o.RecommendationID)
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO outcomes
 (recommendation_id, measured_at, window_days, metrics_after, delta_pct, verdict, confidence)
 VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
			o.RecommendationID, o.MeasuredAt, o.WindowDays, after, delta, string(o.Verdict), o.Confidence).Scan(&out.ID)
		if err != nil {
			return dbErr(op, err)
		}
		return nil
	})
	if err != nil {
		return registry.Outcome{}, err
	}
	return out, nil
}
