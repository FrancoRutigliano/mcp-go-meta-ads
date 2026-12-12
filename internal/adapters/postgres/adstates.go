package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

const adStateColumns = `ad_id, state, since, reason, (spend_since_state * 100)::bigint`

// GetAdState devuelve el estado actual de un anuncio.
func (s *Store) GetAdState(ctx context.Context, adID string) (registry.AdStateRecord, bool, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+adStateColumns+` FROM ad_states WHERE ad_id = $1`, adID)
	r, err := scanAdState(row)
	if errors.Is(err, sql.ErrNoRows) {
		return registry.AdStateRecord{}, false, nil
	}
	if err != nil {
		return registry.AdStateRecord{}, false, dbErr("postgres.GetAdState", err)
	}
	return r, true, nil
}

// SaveAdState guarda el estado y su historial en una transacción, sólo si el
// estado guardado sigue siendo change.From (nil: el anuncio no tenía estado).
func (s *Store) SaveAdState(ctx context.Context, r registry.AdStateRecord, c registry.AdStateChange) error {
	const op = "postgres.SaveAdState"
	return s.withTx(ctx, op, func(tx *sql.Tx) error {
		var (
			res sql.Result
			err error
		)
		if c.From == nil {
			res, err = tx.ExecContext(ctx, `INSERT INTO ad_states (ad_id, state, since, reason, spend_since_state)
 VALUES ($1,$2,$3,$4,$5::numeric) ON CONFLICT (ad_id) DO NOTHING`,
				r.AdID, string(r.State), r.Since, r.Reason, numeric(r.SpendSinceState))
		} else {
			res, err = tx.ExecContext(ctx, `UPDATE ad_states SET state = $2, since = $3, reason = $4,
 spend_since_state = $5::numeric WHERE ad_id = $1 AND state = $6`,
				r.AdID, string(r.State), r.Since, r.Reason, numeric(r.SpendSinceState), string(*c.From))
		}
		if err != nil {
			return dbErr(op, err)
		}
		n, err := affected(op, res)
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: el estado del anuncio %s cambió", registry.ErrConflict, r.AdID)
		}
		var from *string
		if c.From != nil {
			f := string(*c.From)
			from = &f
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO ad_state_history (ad_id, from_state, to_state, reason, changed_at)
 VALUES ($1,$2,$3,$4,$5)`, c.AdID, from, string(c.To), c.Reason, c.ChangedAt); err != nil {
			return dbErr(op, err)
		}
		return nil
	})
}

// ListAdStates devuelve el estado actual de todos los anuncios.
func (s *Store) ListAdStates(ctx context.Context) ([]registry.AdStateRecord, error) {
	const op = "postgres.ListAdStates"
	rows, err := s.db.QueryContext(ctx, `SELECT `+adStateColumns+` FROM ad_states ORDER BY since DESC LIMIT $1`, maxListLimit)
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	var out []registry.AdStateRecord
	for rows.Next() {
		r, err := scanAdState(rows)
		if err != nil {
			return nil, dbErr(op, err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(op, err)
	}
	return out, nil
}

func scanAdState(row scanner) (registry.AdStateRecord, error) {
	var (
		r     registry.AdStateRecord
		state string
		spend int64
	)
	if err := row.Scan(&r.AdID, &state, &r.Since, &r.Reason, &spend); err != nil {
		return registry.AdStateRecord{}, err
	}
	r.State, r.SpendSinceState = registry.AdState(state), domain.Money{Cents: spend}
	return r, nil
}
