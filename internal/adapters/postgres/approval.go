package postgres

import (
	"context"
	"database/sql"
	"time"
)

// ConsumeApprovalStep registra step como usado sólo si es posterior al último
// usado. Devuelve false si el código ya se usó (o uno más nuevo).
func (s *Store) ConsumeApprovalStep(ctx context.Context, step int64) (bool, error) {
	const op = "postgres.ConsumeApprovalStep"
	res, err := s.db.ExecContext(ctx, `INSERT INTO approval_totp (id, last_step) VALUES (1, $1)
 ON CONFLICT (id) DO UPDATE SET last_step = EXCLUDED.last_step
 WHERE approval_totp.last_step < EXCLUDED.last_step`, step)
	if err != nil {
		return false, dbErr(op, err)
	}
	n, err := affected(op, res)
	return n == 1, err
}

// failureRetention es cuánto se guardan los códigos incorrectos: más que la
// ventana más larga del bloqueo.
const failureRetention = 48 * time.Hour

// RecordApprovalFailure guarda un código incorrecto y borra los viejos.
func (s *Store) RecordApprovalFailure(ctx context.Context, at time.Time) error {
	const op = "postgres.RecordApprovalFailure"
	return s.withTx(ctx, op, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO approval_failures (failed_at) VALUES ($1)`, at); err != nil {
			return dbErr(op, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM approval_failures WHERE failed_at < $1`, at.Add(-failureRetention)); err != nil {
			return dbErr(op, err)
		}
		return nil
	})
}

// CountApprovalFailures cuenta los códigos incorrectos desde since.
func (s *Store) CountApprovalFailures(ctx context.Context, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM approval_failures WHERE failed_at >= $1`, since).Scan(&n)
	if err != nil {
		return 0, dbErr("postgres.CountApprovalFailures", err)
	}
	return n, nil
}
