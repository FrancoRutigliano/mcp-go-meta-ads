package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mashats/meta-ads-manager/internal/domain/maillearning"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

var _ ports.MailLearningStore = (*Store)(nil)

const mailLearningColumns = `id, variable, metric, statement, array_to_json(evidence_email_ids), effect_pct_avg::float8,
 n_tests, confidence::float8, contradictions, status, last_updated, array_to_json(evidence_campaign_ids)`

// CreateMailLearning guarda una lección nueva.
func (s *Store) CreateMailLearning(ctx context.Context, l maillearning.Learning) (maillearning.Learning, error) {
	row := s.db.QueryRowContext(ctx, `INSERT INTO mail_learnings
 (variable, metric, statement, evidence_email_ids, effect_pct_avg, n_tests, confidence, contradictions, status, last_updated,
  evidence_campaign_ids)
 VALUES ($1,$2,$3,$4::bigint[],$5,$6,$7,$8,$9,$10,$11::bigint[]) RETURNING `+mailLearningColumns,
		string(l.Variable), string(l.Metric), l.Statement, pgArray(l.EvidenceEmailIDs), l.EffectPctAvg, l.NTests,
		l.Confidence, l.Contradictions, string(l.Status), l.LastUpdated, pgArray(l.EvidenceCampaignIDs))
	out, err := scanMailLearning(row)
	if err != nil {
		return maillearning.Learning{}, dbErr("postgres.CreateMailLearning", err)
	}
	return out, nil
}

// GetMailLearning lee una lección por id.
func (s *Store) GetMailLearning(ctx context.Context, id int64) (maillearning.Learning, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+mailLearningColumns+` FROM mail_learnings WHERE id = $1`, id)
	l, err := scanMailLearning(row)
	if err != nil {
		return maillearning.Learning{}, notFound("postgres.GetMailLearning", err, fmt.Sprintf("la lección de mails %d", id))
	}
	return l, nil
}

// UpdateMailLearning guarda los cambios con bloqueo optimista (n_tests sólo crece).
func (s *Store) UpdateMailLearning(ctx context.Context, l maillearning.Learning, prevNTests int) error {
	const op = "postgres.UpdateMailLearning"
	res, err := s.db.ExecContext(ctx, `UPDATE mail_learnings SET evidence_email_ids = $2::bigint[], effect_pct_avg = $3,
 n_tests = $4, confidence = $5, contradictions = $6, status = $7, last_updated = $8, evidence_campaign_ids = $10::bigint[]
 WHERE id = $1 AND n_tests = $9`,
		l.ID, pgArray(l.EvidenceEmailIDs), l.EffectPctAvg, l.NTests, l.Confidence,
		l.Contradictions, string(l.Status), l.LastUpdated, prevNTests, pgArray(l.EvidenceCampaignIDs))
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
	if _, err := s.GetMailLearning(ctx, l.ID); err != nil {
		return err
	}
	return fmt.Errorf("%w: la lección de mails %d", registry.ErrConflict, l.ID)
}

// ListMailLearnings devuelve las lecciones activas, de la más confiable a la menos.
func (s *Store) ListMailLearnings(ctx context.Context, v maillearning.Variable, m maillearning.Metric, minConfidence float64) ([]maillearning.Learning, error) {
	const op = "postgres.ListMailLearnings"
	rows, err := s.db.QueryContext(ctx, `SELECT `+mailLearningColumns+` FROM mail_learnings
 WHERE status = 'active' AND ($1 = '' OR variable = $1) AND ($2 = '' OR metric = $2) AND confidence >= $3
 ORDER BY confidence DESC, n_tests DESC, id DESC LIMIT $4`, string(v), string(m), minConfidence, maxListLimit)
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	var out []maillearning.Learning
	for rows.Next() {
		l, err := scanMailLearning(rows)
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

// UnsentEmails devuelve, en orden, los ids que no son mails de recuperación
// que salieron.
func (s *Store) UnsentEmails(ctx context.Context, ids []int64) ([]int64, error) {
	return s.missingIDs(ctx, "postgres.UnsentEmails", `SELECT id FROM unnest($1::bigint[]) WITH ORDINALITY AS u(id, n)
 WHERE NOT EXISTS (SELECT 1 FROM recovery_emails r WHERE r.id = u.id AND r.status IN ('sent','uncertain'))
 ORDER BY n`, ids)
}

// UnsentCampaigns devuelve, en orden, los ids que no son campañas con algún
// mail enviado.
func (s *Store) UnsentCampaigns(ctx context.Context, ids []int64) ([]int64, error) {
	return s.missingIDs(ctx, "postgres.UnsentCampaigns", `SELECT id FROM unnest($1::bigint[]) WITH ORDINALITY AS u(id, n)
 WHERE NOT EXISTS (SELECT 1 FROM mail_campaign_recipients r WHERE r.campaign_id = u.id AND r.status IN ('sent','uncertain'))
 ORDER BY n`, ids)
}

func (s *Store) missingIDs(ctx context.Context, op, query string, ids []int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, query, pgArray(ids))
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, dbErr(op, err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(op, err)
	}
	return out, nil
}

func scanMailLearning(row scanner) (maillearning.Learning, error) {
	var (
		l                       maillearning.Learning
		variable, metric, state string
		ids, campaignIDs        []byte
	)
	err := row.Scan(&l.ID, &variable, &metric, &l.Statement, &ids, &l.EffectPctAvg, &l.NTests,
		&l.Confidence, &l.Contradictions, &state, &l.LastUpdated, &campaignIDs)
	if err != nil {
		return maillearning.Learning{}, err
	}
	if err := json.Unmarshal(ids, &l.EvidenceEmailIDs); err != nil {
		return maillearning.Learning{}, fmt.Errorf("evidencia ilegible: %w", err)
	}
	if err := json.Unmarshal(campaignIDs, &l.EvidenceCampaignIDs); err != nil {
		return maillearning.Learning{}, fmt.Errorf("evidencia de campañas ilegible: %w", err)
	}
	l.Variable, l.Metric, l.Status = maillearning.Variable(variable), maillearning.Metric(metric), maillearning.Status(state)
	return l, nil
}
