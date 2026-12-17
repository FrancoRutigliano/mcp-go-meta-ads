package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
)

const campaignRecipientColumns = `id, campaign_id, customer_id, recipient, first_name, version, status, detail, claimed_at, sent_at, provider_id`

// campaignSendLock serializa tomar personas y frenar campañas entre
// servidores (durante un deploy andan dos un rato): así el cupo y el tope se
// cuentan bien y no sale un mail después de frenar.
const campaignSendLock = 620062

// ClaimCampaignRecipient toma la próxima persona de la mitad si hay lugar.
func (s *Store) ClaimCampaignRecipient(ctx context.Context, c mailcampaign.Claim) (mailcampaign.Recipient, bool, error) {
	const op = "postgres.ClaimCampaignRecipient"
	var (
		out   mailcampaign.Recipient
		found bool
	)
	err := s.withTx(ctx, op, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, campaignSendLock); err != nil {
			return dbErr(op, err)
		}
		row := tx.QueryRowContext(ctx, `UPDATE mail_campaign_recipients SET status = 'sending', claimed_at = $3
 WHERE id = (SELECT id FROM mail_campaign_recipients WHERE campaign_id = $1 AND version = $2 AND status = 'pending'
   ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED)
 AND EXISTS (SELECT 1 FROM mail_campaigns WHERE id = $1 AND status = 'sending')
 AND (SELECT count(*) FROM mail_campaign_recipients
   WHERE claimed_at >= $4 AND status IN ('sending','sent','uncertain','failed'))
   + (SELECT COALESCE(sum(mails), 0) FROM mail_campaign_tests
   WHERE created_at >= $4 AND status IN ('sending','sent','failed')) < $6
 AND (SELECT count(*) FROM mail_campaign_recipients
   WHERE campaign_id = $1 AND version = $2 AND claimed_at >= $4 AND status IN ('sending','sent','uncertain','failed')) < $5
 RETURNING `+campaignRecipientColumns, c.CampaignID, c.Label, c.At, c.Since, c.VersionQuota, c.DailyCap)
		r, err := scanCampaignRecipient(row)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil
		case err != nil:
			return dbErr(op, err)
		}
		out, found = r, true
		return nil
	})
	return out, found, err
}

// UpdateCampaignRecipient guarda cómo terminó, sólo si seguía "sending".
func (s *Store) UpdateCampaignRecipient(ctx context.Context, r mailcampaign.Recipient) error {
	const op = "postgres.UpdateCampaignRecipient"
	res, err := s.db.ExecContext(ctx, `UPDATE mail_campaign_recipients SET status = $2, detail = $3, sent_at = $4, provider_id = $5
 WHERE id = $1 AND status = 'sending'`, r.ID, string(r.Status), r.Detail, r.SentAt, r.ProviderID)
	if err != nil {
		return dbErr(op, err)
	}
	return expectOne(op, res)
}

// ReleaseCampaignRecipient devuelve a la fila a quien seguro no recibió el mail.
func (s *Store) ReleaseCampaignRecipient(ctx context.Context, id int64) error {
	const op = "postgres.ReleaseCampaignRecipient"
	res, err := s.db.ExecContext(ctx, `UPDATE mail_campaign_recipients SET status = 'pending', claimed_at = NULL
 WHERE id = $1 AND status = 'sending'`, id)
	if err != nil {
		return dbErr(op, err)
	}
	return expectOne(op, res)
}

// MarkStuckCampaignRecipients: un "sending" viejo quedó así porque se cortó
// el proceso. No se sabe si salió, así que no se reintenta.
func (s *Store) MarkStuckCampaignRecipients(ctx context.Context, before time.Time) (int, error) {
	const op = "postgres.MarkStuckCampaignRecipients"
	res, err := s.db.ExecContext(ctx, `UPDATE mail_campaign_recipients SET status = 'uncertain',
 detail = 'se cortó el servidor mientras salía: no se sabe si llegó' WHERE status = 'sending' AND claimed_at < $1`, before)
	if err != nil {
		return 0, dbErr(op, err)
	}
	n, err := affected(op, res)
	return int(n), err
}

// GetCampaignRecipient lee una persona del grupo.
func (s *Store) GetCampaignRecipient(ctx context.Context, id int64) (mailcampaign.Recipient, error) {
	const op = "postgres.GetCampaignRecipient"
	r, err := scanCampaignRecipient(s.db.QueryRowContext(ctx, `SELECT `+campaignRecipientColumns+` FROM mail_campaign_recipients WHERE id = $1`, id))
	if err != nil {
		return mailcampaign.Recipient{}, notFound(op, err, fmt.Sprintf("la persona %d de una campaña", id))
	}
	return r, nil
}

// CountCampaignAttemptsSince son los mails de campaña tomados desde since,
// salieran o no se sepa, más los de prueba (DECISIONES.md #63).
func (s *Store) CountCampaignAttemptsSince(ctx context.Context, since time.Time) (int, error) {
	return s.countInt(ctx, "postgres.CountCampaignAttemptsSince", `SELECT (SELECT count(*) FROM mail_campaign_recipients
 WHERE claimed_at >= $1 AND status IN ('sending','sent','uncertain','failed')) + `+campaignTestMailsSince, since)
}

// CountVersionAttemptsSince son los de una mitad tomados desde since.
func (s *Store) CountVersionAttemptsSince(ctx context.Context, campaignID int64, label string, since time.Time) (int, error) {
	return s.countInt(ctx, "postgres.CountVersionAttemptsSince", `SELECT count(*) FROM mail_campaign_recipients
 WHERE campaign_id = $1 AND version = $2 AND claimed_at >= $3 AND status IN ('sending','sent','uncertain','failed')`, campaignID, label, since)
}

func (s *Store) countInt(ctx context.Context, op, query string, args ...any) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		return 0, dbErr(op, err)
	}
	return n, nil
}

// CampaignHealth cuenta enviados, rebotados y con queja.
func (s *Store) CampaignHealth(ctx context.Context, id int64) (mailcampaign.Health, error) {
	const op = "postgres.CampaignHealth"
	var h mailcampaign.Health
	err := s.db.QueryRowContext(ctx, `SELECT count(*),
  count(*) FILTER (WHERE EXISTS (SELECT 1 FROM mail_events m WHERE m.email_id = r.provider_id AND m.kind = 'bounced')),
  count(*) FILTER (WHERE EXISTS (SELECT 1 FROM mail_events m WHERE m.email_id = r.provider_id AND m.kind = 'complained'))
 FROM mail_campaign_recipients r WHERE r.campaign_id = $1 AND r.status IN ('sent','uncertain')`, id).
		Scan(&h.Sent, &h.Bounced, &h.Complained)
	if err != nil {
		return mailcampaign.Health{}, dbErr(op, err)
	}
	return h, nil
}

// CampaignStats son los números de cada mitad, con lo que avisó Resend.
func (s *Store) CampaignStats(ctx context.Context, id int64) ([]mailcampaign.VersionStats, error) {
	const op = "postgres.CampaignStats"
	rows, err := s.db.QueryContext(ctx, `SELECT r.version, count(*),
  count(*) FILTER (WHERE r.status IN ('pending','sending')),
  count(*) FILTER (WHERE r.status IN ('sent','uncertain')),
  count(*) FILTER (WHERE r.status = 'skipped'),
  count(*) FILTER (WHERE r.status = 'failed'),
  count(*) FILTER (WHERE e.delivered), count(*) FILTER (WHERE e.opened), count(*) FILTER (WHERE e.clicked),
  count(*) FILTER (WHERE e.bounced), count(*) FILTER (WHERE e.complained),
  count(*) FILTER (WHERE r.sent_at IS NOT NULL AND EXISTS (SELECT 1 FROM email_unsubscribes u
    WHERE u.address = r.recipient AND u.unsubscribed_at >= r.sent_at))
 FROM mail_campaign_recipients r
 LEFT JOIN LATERAL (SELECT bool_or(m.kind = 'delivered') AS delivered, bool_or(m.kind = 'opened') AS opened,
   bool_or(m.kind = 'clicked') AS clicked, bool_or(m.kind = 'bounced') AS bounced, bool_or(m.kind = 'complained') AS complained
   FROM mail_events m WHERE r.provider_id <> '' AND m.email_id = r.provider_id) e ON true
 WHERE r.campaign_id = $1 GROUP BY r.version ORDER BY r.version`, id)
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	var out []mailcampaign.VersionStats
	for rows.Next() {
		var v mailcampaign.VersionStats
		if err := rows.Scan(&v.Label, &v.Recipients, &v.Pending, &v.Sent, &v.Skipped, &v.Failed, &v.Delivered, &v.Opened,
			&v.Clicked, &v.Bounced, &v.Complained, &v.Unsubscribed); err != nil {
			return nil, dbErr(op, err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(op, err)
	}
	return out, nil
}

// CampaignSent son las personas a las que ya les salió el mail, para cruzar
// con las ventas.
func (s *Store) CampaignSent(ctx context.Context, id int64) ([]mailcampaign.Recipient, error) {
	const op = "postgres.CampaignSent"
	rows, err := s.db.QueryContext(ctx, `SELECT `+campaignRecipientColumns+` FROM mail_campaign_recipients
 WHERE campaign_id = $1 AND status IN ('sent','uncertain') AND recipient <> '' ORDER BY id`, id)
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	var out []mailcampaign.Recipient
	for rows.Next() {
		r, err := scanCampaignRecipient(rows)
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

func scanCampaignRecipient(row rowScanner) (mailcampaign.Recipient, error) {
	var (
		r      mailcampaign.Recipient
		status string
	)
	if err := row.Scan(&r.ID, &r.CampaignID, &r.CustomerID, &r.Email, &r.FirstName, &r.Version, &status, &r.Detail,
		&r.ClaimedAt, &r.SentAt, &r.ProviderID); err != nil {
		return mailcampaign.Recipient{}, err
	}
	r.Status = mailcampaign.RecipientStatus(status)
	return r, nil
}
