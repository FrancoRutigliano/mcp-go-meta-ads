package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

var _ ports.CreativeStore = (*Store)(nil)

const deletionColumns = `id, key, size_bytes, reason, status, detail, proposed_at, approved_by, approved_at, deleted_at`

// CreativeAds devuelve los anuncios que usa cada archivo.
func (s *Store) CreativeAds(ctx context.Context) (map[string][]string, error) {
	const op = "postgres.CreativeAds"
	rows, err := s.db.QueryContext(ctx, `SELECT key, ad_id FROM creative_ads ORDER BY key, ad_id`)
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var key, adID string
		if err := rows.Scan(&key, &adID); err != nil {
			return nil, dbErr(op, err)
		}
		out[key] = append(out[key], adID)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(op, err)
	}
	return out, nil
}

// LinkCreativeAd registra que un anuncio usa un archivo. Repetirlo no cambia nada.
func (s *Store) LinkCreativeAd(ctx context.Context, key, adID string) error {
	const op = "postgres.LinkCreativeAd"
	_, err := s.db.ExecContext(ctx, `INSERT INTO creative_ads (key, ad_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, key, adID)
	if err != nil {
		return dbErr(op, err)
	}
	return nil
}

// CreateCreativeDeletion guarda el pedido pendiente.
func (s *Store) CreateCreativeDeletion(ctx context.Context, d creative.Deletion) (creative.Deletion, error) {
	const op = "postgres.CreateCreativeDeletion"
	err := s.db.QueryRowContext(ctx, `INSERT INTO creative_deletions (key, size_bytes, reason, status, proposed_at)
 VALUES ($1, $2, $3, $4, $5) RETURNING id`, d.Key, d.Size, d.Reason, string(d.Status), d.ProposedAt).Scan(&d.ID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return creative.Deletion{}, creative.ErrAlreadyProposed
	}
	if err != nil {
		return creative.Deletion{}, dbErr(op, err)
	}
	return d, nil
}

// GetCreativeDeletion lee un pedido por id.
func (s *Store) GetCreativeDeletion(ctx context.Context, id int64) (creative.Deletion, error) {
	const op = "postgres.GetCreativeDeletion"
	d, err := scanDeletion(s.db.QueryRowContext(ctx, `SELECT `+deletionColumns+` FROM creative_deletions WHERE id = $1`, id))
	if err != nil {
		return creative.Deletion{}, notFound(op, err, fmt.Sprintf("el borrado %d", id))
	}
	return d, nil
}

// PendingCreativeDeletion es el pedido pendiente del archivo, si hay.
func (s *Store) PendingCreativeDeletion(ctx context.Context, key string) (creative.Deletion, bool, error) {
	const op = "postgres.PendingCreativeDeletion"
	d, err := scanDeletion(s.db.QueryRowContext(ctx, `SELECT `+deletionColumns+` FROM creative_deletions
 WHERE key = $1 AND status = 'pending'`, key))
	if errors.Is(err, sql.ErrNoRows) {
		return creative.Deletion{}, false, nil
	}
	if err != nil {
		return creative.Deletion{}, false, dbErr(op, err)
	}
	return d, true, nil
}

func scanDeletion(row rowScanner) (creative.Deletion, error) {
	var (
		d      creative.Deletion
		status string
	)
	err := row.Scan(&d.ID, &d.Key, &d.Size, &d.Reason, &status, &d.Detail, &d.ProposedAt, &d.ApprovedBy, &d.ApprovedAt, &d.DeletedAt)
	if err != nil {
		return creative.Deletion{}, err
	}
	d.Status = creative.Status(status)
	return d, nil
}

// UpdateCreativeDeletion guarda el estado nuevo sólo si sigue en from.
func (s *Store) UpdateCreativeDeletion(ctx context.Context, d creative.Deletion, from creative.Status) error {
	const op = "postgres.UpdateCreativeDeletion"
	res, err := s.db.ExecContext(ctx, `UPDATE creative_deletions SET status = $1, detail = $2, approved_by = $3,
 approved_at = $4, deleted_at = $5 WHERE id = $6 AND status = $7`,
		string(d.Status), d.Detail, d.ApprovedBy, d.ApprovedAt, d.DeletedAt, d.ID, string(from))
	if err != nil {
		return dbErr(op, err)
	}
	n, err := affected(op, res)
	if err != nil {
		return err
	}
	if n != 1 {
		return registry.ErrConflict
	}
	return nil
}
