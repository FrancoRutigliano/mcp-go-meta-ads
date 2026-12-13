package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

const (
	defaultListLimit = 50
	maxListLimit     = 200
)

const recColumns = `id, created_at, target_type, target_id, type, variable_changed, hypothesis,
 expected_effect, baseline_metrics, (cost_estimate * 100)::bigint, status, approved_by,
 approved_at, rejected_reason, fingerprint, main_value`

// CreateRecommendation guarda una recomendación nueva.
func (s *Store) CreateRecommendation(ctx context.Context, r registry.Recommendation) (registry.Recommendation, error) {
	const op = "postgres.CreateRecommendation"
	baseline, err := json.Marshal(r.Baseline)
	if err != nil {
		return registry.Recommendation{}, dbErr(op, err)
	}
	var cost *string
	if r.CostEstimate != nil {
		c := numeric(*r.CostEstimate)
		cost = &c
	}
	row := s.db.QueryRowContext(ctx, `INSERT INTO recommendations
 (created_at, target_type, target_id, type, variable_changed, hypothesis, expected_effect,
  baseline_metrics, cost_estimate, status, fingerprint, main_value)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::numeric,$10,$11,$12)
 RETURNING `+recColumns,
		r.CreatedAt, string(r.TargetType), r.TargetID, string(r.Type), string(r.Variable),
		r.Hypothesis, r.ExpectedEffect, baseline, cost, string(r.Status), r.Fingerprint, nullable(r.MainValue))
	out, err := scanRec(row)
	if err != nil {
		return registry.Recommendation{}, dbErr(op, err)
	}
	return out, nil
}

// GetRecommendation devuelve una recomendación por id.
func (s *Store) GetRecommendation(ctx context.Context, id int64) (registry.Recommendation, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+recColumns+` FROM recommendations WHERE id = $1`, id)
	r, err := scanRec(row)
	if err != nil {
		return registry.Recommendation{}, notFound("postgres.GetRecommendation", err, fmt.Sprintf("la recomendación %d", id))
	}
	return r, nil
}

// UpdateRecommendationStatus cambia el estado sólo si sigue siendo from.
func (s *Store) UpdateRecommendationStatus(ctx context.Context, r registry.Recommendation, from registry.Status) error {
	const op = "postgres.UpdateRecommendationStatus"
	res, err := s.db.ExecContext(ctx, `UPDATE recommendations
 SET status = $2, approved_by = $3, approved_at = $4, rejected_reason = $5
 WHERE id = $1 AND status = $6`,
		r.ID, string(r.Status), nullable(r.ApprovedBy), r.ApprovedAt, nullable(r.RejectedReason), string(from))
	if err != nil {
		return dbErr(op, err)
	}
	n, err := affected(op, res)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: la recomendación %d ya no está en estado %s", registry.ErrConflict, r.ID, from)
	}
	return nil
}

// ListRecommendations lista con filtros opcionales.
func (s *Store) ListRecommendations(ctx context.Context, f ports.RecommendationFilter) ([]registry.Recommendation, error) {
	const op = "postgres.ListRecommendations"
	limit := f.Limit
	if limit <= 0 {
		limit = defaultListLimit
	}
	limit = min(limit, maxListLimit)
	rows, err := s.db.QueryContext(ctx, `SELECT `+recColumns+` FROM recommendations
 WHERE ($1 = '' OR status::text = $1)
   AND ($2 = '' OR target_id = $2)
   AND ($3::timestamptz IS NULL OR created_at >= $3)
   AND ($4 = '' OR variable_changed::text = $4)
 ORDER BY id DESC LIMIT $5`,
		string(f.Status), f.TargetID, f.Since, string(f.Variable), limit)
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	var out []registry.Recommendation
	for rows.Next() {
		r, err := scanRec(rows)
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

// HasFailedFingerprint indica si esa idea ya se midió sin mejorar.
func (s *Store) HasFailedFingerprint(ctx context.Context, fingerprint string) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT 1 FROM recommendations r JOIN outcomes o ON o.recommendation_id = r.id
 WHERE r.fingerprint = $1 AND o.verdict IN ('same','worse'))`, fingerprint).Scan(&exists)
	if err != nil {
		return false, dbErr("postgres.HasFailedFingerprint", err)
	}
	return exists, nil
}

type scanner interface{ Scan(dest ...any) error }

func scanRec(row scanner) (registry.Recommendation, error) {
	var (
		r                                 registry.Recommendation
		targetType, typ, variable, status string
		baseline                          []byte
		cost                              sql.NullInt64
		approvedBy, rejected, mainValue   sql.NullString
		approvedAt                        sql.NullTime
	)
	err := row.Scan(&r.ID, &r.CreatedAt, &targetType, &r.TargetID, &typ, &variable, &r.Hypothesis,
		&r.ExpectedEffect, &baseline, &cost, &status, &approvedBy, &approvedAt, &rejected, &r.Fingerprint, &mainValue)
	if err != nil {
		return registry.Recommendation{}, err
	}
	if err := json.Unmarshal(baseline, &r.Baseline); err != nil {
		return registry.Recommendation{}, fmt.Errorf("línea base ilegible: %w", err)
	}
	r.TargetType, r.Type = registry.TargetType(targetType), registry.Type(typ)
	r.Variable, r.Status = registry.Variable(variable), registry.Status(status)
	r.ApprovedBy, r.RejectedReason, r.MainValue = approvedBy.String, rejected.String, mainValue.String
	if cost.Valid {
		r.CostEstimate = &domain.Money{Cents: cost.Int64}
	}
	if approvedAt.Valid {
		t := approvedAt.Time.In(time.UTC)
		r.ApprovedAt = &t
	}
	return r, nil
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
