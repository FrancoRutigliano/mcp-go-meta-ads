package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

const spendColumns = `to_char(date, 'YYYY-MM-DD'), (spent_today * 100)::bigint,
 (daily_cap * 100)::bigint, brake_triggered, brake_reason`

// GetSpendGuard lee el control de gasto de un día (AAAA-MM-DD).
func (s *Store) GetSpendGuard(ctx context.Context, date string) (registry.SpendGuard, bool, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+spendColumns+` FROM spend_guard WHERE date = $1::date`, date)
	return scanSpend("postgres.GetSpendGuard", row)
}

// LatestSpendGuardBefore lee el control más reciente anterior a date.
func (s *Store) LatestSpendGuardBefore(ctx context.Context, date string) (registry.SpendGuard, bool, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+spendColumns+` FROM spend_guard
 WHERE date < $1::date ORDER BY date DESC LIMIT 1`, date)
	return scanSpend("postgres.LatestSpendGuardBefore", row)
}

// EnsureSpendGuard crea la fila del día heredando tope y freno del último día,
// sin pisar una fila que otro proceso haya creado en el medio.
func (s *Store) EnsureSpendGuard(ctx context.Context, date string) (registry.SpendGuard, bool, error) {
	_, err := s.db.ExecContext(ctx, `INSERT INTO spend_guard (date, spent_today, daily_cap, brake_triggered, brake_reason)
 SELECT $1::date, 0, daily_cap, brake_triggered, brake_reason FROM spend_guard
 WHERE date < $1::date ORDER BY date DESC LIMIT 1
 ON CONFLICT (date) DO NOTHING`, date)
	if err != nil {
		return registry.SpendGuard{}, false, dbErr("postgres.EnsureSpendGuard", err)
	}
	return s.GetSpendGuard(ctx, date)
}

// SetDailyCap cambia sólo el tope del día. El freno heredado se conserva.
func (s *Store) SetDailyCap(ctx context.Context, date string, cap domain.Money) (registry.SpendGuard, error) {
	const op = "postgres.SetDailyCap"
	if _, _, err := s.EnsureSpendGuard(ctx, date); err != nil {
		return registry.SpendGuard{}, err
	}
	row := s.db.QueryRowContext(ctx, `INSERT INTO spend_guard (date, spent_today, daily_cap)
 VALUES ($1::date, 0, $2::numeric)
 ON CONFLICT (date) DO UPDATE SET daily_cap = EXCLUDED.daily_cap
 RETURNING `+spendColumns, date, numeric(cap))
	g, _, err := scanSpend(op, row)
	return g, err
}

// SetBrake activa o libera el freno del día.
func (s *Store) SetBrake(ctx context.Context, date string, triggered bool, reason string) error {
	const op = "postgres.SetBrake"
	if !triggered {
		reason = ""
	}
	res, err := s.db.ExecContext(ctx, `UPDATE spend_guard SET brake_triggered = $2, brake_reason = $3
 WHERE date = $1::date`, date, triggered, nullable(reason))
	if err != nil {
		return dbErr(op, err)
	}
	n, err := affected(op, res)
	if err != nil {
		return err
	}
	if n == 0 {
		return notFound(op, sql.ErrNoRows, fmt.Sprintf("el control de gasto del %s", date))
	}
	return nil
}

func scanSpend(op string, row scanner) (registry.SpendGuard, bool, error) {
	var (
		g           registry.SpendGuard
		spent, dcap int64
		reason      sql.NullString
	)
	err := row.Scan(&g.Date, &spent, &dcap, &g.BrakeTriggered, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return registry.SpendGuard{}, false, nil
	}
	if err != nil {
		return registry.SpendGuard{}, false, dbErr(op, err)
	}
	g.SpentToday, g.DailyCap = domain.Money{Cents: spent}, domain.Money{Cents: dcap}
	g.BrakeReason = reason.String
	return g, true, nil
}
