package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
)

// campaignTestMailsSince suma los mails de prueba desde el parámetro $1
// (DECISIONES.md #63): cuentan para el tope diario de mails de campaña.
const campaignTestMailsSince = `(SELECT COALESCE(sum(mails), 0) FROM mail_campaign_tests
   WHERE created_at >= $1 AND status IN ('sending','sent','failed'))`

const campaignTestColumns = `id, campaign_id, fingerprint, mails, status, detail, created_at`

// ReserveCampaignTest guarda la prueba si sus mails entran en el tope del día.
func (s *Store) ReserveCampaignTest(ctx context.Context, t mailcampaign.TestMail, since time.Time, dailyCap int) (mailcampaign.TestMail, bool, error) {
	const op = "postgres.ReserveCampaignTest"
	var (
		out   mailcampaign.TestMail
		found bool
	)
	err := s.withTx(ctx, op, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, campaignSendLock); err != nil {
			return dbErr(op, err)
		}
		row := tx.QueryRowContext(ctx, `INSERT INTO mail_campaign_tests (campaign_id, fingerprint, mails, status, detail, created_at)
 SELECT $2::bigint, $3::text, $4::int, $5::text, $6::text, $7::timestamptz
 WHERE (SELECT count(*) FROM mail_campaign_recipients
   WHERE claimed_at >= $1 AND status IN ('sending','sent','uncertain','failed')) + `+campaignTestMailsSince+` + $4::int <= $8::int
 RETURNING `+campaignTestColumns,
			since, t.CampaignID, t.Fingerprint, t.Mails, string(t.Status), t.Detail, t.CreatedAt, dailyCap)
		got, err := scanCampaignTest(row)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil
		case err != nil:
			return dbErr(op, err)
		}
		out, found = got, true
		return nil
	})
	return out, found, err
}

// FinishCampaignTest guarda cómo terminó la prueba, sólo si seguía "sending".
func (s *Store) FinishCampaignTest(ctx context.Context, t mailcampaign.TestMail) error {
	const op = "postgres.FinishCampaignTest"
	res, err := s.db.ExecContext(ctx, `UPDATE mail_campaign_tests SET status = $2, mails = $3, detail = $4
 WHERE id = $1 AND status = 'sending'`, t.ID, string(t.Status), t.Mails, t.Detail)
	if err != nil {
		return dbErr(op, err)
	}
	return expectOne(op, res)
}

// LatestCampaignTest es la última prueba de la campaña que salió entera.
func (s *Store) LatestCampaignTest(ctx context.Context, campaignID int64) (mailcampaign.TestMail, bool, error) {
	const op = "postgres.LatestCampaignTest"
	t, err := scanCampaignTest(s.db.QueryRowContext(ctx, `SELECT `+campaignTestColumns+` FROM mail_campaign_tests
 WHERE campaign_id = $1 AND status = 'sent' ORDER BY id DESC LIMIT 1`, campaignID))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return mailcampaign.TestMail{}, false, nil
	case err != nil:
		return mailcampaign.TestMail{}, false, dbErr(op, err)
	}
	return t, true, nil
}

func scanCampaignTest(row *sql.Row) (mailcampaign.TestMail, error) {
	var (
		t      mailcampaign.TestMail
		status string
	)
	if err := row.Scan(&t.ID, &t.CampaignID, &t.Fingerprint, &t.Mails, &status, &t.Detail, &t.CreatedAt); err != nil {
		return mailcampaign.TestMail{}, err
	}
	t.Status = mailcampaign.TestStatus(status)
	return t, nil
}
