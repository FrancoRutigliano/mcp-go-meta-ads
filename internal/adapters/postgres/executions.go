package postgres

import (
	"context"

	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// LogExecution guarda una llamada de escritura.
func (s *Store) LogExecution(ctx context.Context, e registry.Execution) error {
	var result any
	if e.Result != nil {
		result = []byte(e.Result)
	}
	params := []byte(e.Params)
	if params == nil {
		params = []byte("{}")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO executions
 (recommendation_id, executed_at, tool, params, result, error) VALUES ($1,$2,$3,$4,$5,$6)`,
		e.RecommendationID, e.ExecutedAt, e.Tool, params, result, nullable(e.Error))
	if err != nil {
		return dbErr("postgres.LogExecution", err)
	}
	return nil
}
