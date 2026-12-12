package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

const learningColumns = `id, variable, statement, array_to_json(evidence_ids), effect_pct_avg::float8,
 n_tests, confidence::float8, contradictions, status, last_updated`

// GetLearning devuelve una lección por id.
func (s *Store) GetLearning(ctx context.Context, id int64) (registry.Learning, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+learningColumns+` FROM learnings WHERE id = $1`, id)
	l, err := scanLearning(row)
	if err != nil {
		return registry.Learning{}, notFound("postgres.GetLearning", err, fmt.Sprintf("la lección %d", id))
	}
	return l, nil
}

// CreateLearning guarda una lección nueva.
func (s *Store) CreateLearning(ctx context.Context, l registry.Learning) (registry.Learning, error) {
	row := s.db.QueryRowContext(ctx, `INSERT INTO learnings
 (variable, statement, evidence_ids, effect_pct_avg, n_tests, confidence, contradictions, status, last_updated)
 VALUES ($1,$2,$3::bigint[],$4,$5,$6,$7,$8,$9) RETURNING `+learningColumns,
		string(l.Variable), l.Statement, pgArray(l.EvidenceIDs), l.EffectPctAvg, l.NTests,
		l.Confidence, l.Contradictions, string(l.Status), l.LastUpdated)
	out, err := scanLearning(row)
	if err != nil {
		return registry.Learning{}, dbErr("postgres.CreateLearning", err)
	}
	return out, nil
}

// UpdateLearning guarda los cambios sólo si n_tests sigue siendo prevNTests
// (bloqueo optimista: n_tests sólo crece).
func (s *Store) UpdateLearning(ctx context.Context, l registry.Learning, prevNTests int) error {
	const op = "postgres.UpdateLearning"
	res, err := s.db.ExecContext(ctx, `UPDATE learnings SET statement = $2, evidence_ids = $3::bigint[],
 effect_pct_avg = $4, n_tests = $5, confidence = $6, contradictions = $7, status = $8, last_updated = $9
 WHERE id = $1 AND n_tests = $10`,
		l.ID, l.Statement, pgArray(l.EvidenceIDs), l.EffectPctAvg, l.NTests, l.Confidence,
		l.Contradictions, string(l.Status), l.LastUpdated, prevNTests)
	if err != nil {
		return dbErr(op, err)
	}
	n, err := affected(op, res)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if _, err := s.GetLearning(ctx, l.ID); err != nil {
		return err
	}
	return fmt.Errorf("%w: la lección %d", registry.ErrConflict, l.ID)
}

// ListLearnings devuelve las lecciones activas, opcionalmente de una variable.
func (s *Store) ListLearnings(ctx context.Context, v registry.Variable, minConfidence float64) ([]registry.Learning, error) {
	const op = "postgres.ListLearnings"
	rows, err := s.db.QueryContext(ctx, `SELECT `+learningColumns+` FROM learnings
 WHERE status = 'active' AND ($1 = '' OR variable::text = $1) AND confidence >= $2
 ORDER BY confidence DESC, n_tests DESC LIMIT $3`, string(v), minConfidence, maxListLimit)
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	var out []registry.Learning
	for rows.Next() {
		l, err := scanLearning(rows)
		if err != nil {
			return nil, dbErr(op, err)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(op, err)
	}
	return out, nil
}

func scanLearning(row scanner) (registry.Learning, error) {
	var (
		l               registry.Learning
		variable, state string
		ids             []byte
	)
	err := row.Scan(&l.ID, &variable, &l.Statement, &ids, &l.EffectPctAvg, &l.NTests,
		&l.Confidence, &l.Contradictions, &state, &l.LastUpdated)
	if err != nil {
		return registry.Learning{}, err
	}
	if err := json.Unmarshal(ids, &l.EvidenceIDs); err != nil {
		return registry.Learning{}, fmt.Errorf("evidencia ilegible: %w", err)
	}
	l.Variable, l.Status = registry.Variable(variable), registry.LearningStatus(state)
	return l, nil
}

// pgArray arma el literal de un array de Postgres ({1,2,3}).
func pgArray(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return "{" + strings.Join(parts, ",") + "}"
}
