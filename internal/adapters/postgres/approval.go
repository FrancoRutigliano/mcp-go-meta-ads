package postgres

import "context"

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
