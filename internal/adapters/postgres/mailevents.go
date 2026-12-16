package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/mailevent"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

var _ ports.MailEventStore = (*Store)(nil)

// SaveMailEvent guarda el aviso una sola vez.
func (s *Store) SaveMailEvent(ctx context.Context, e mailevent.Event) (bool, error) {
	const op = "postgres.SaveMailEvent"
	res, err := s.db.ExecContext(ctx, `INSERT INTO mail_events (event_id, email_id, kind, occurred_at, link, bounce_type, detail)
 VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (event_id) DO NOTHING`,
		e.ID, e.EmailID, string(e.Kind), e.At, e.Link, e.BounceType, e.Detail)
	if err != nil {
		return false, dbErr(op, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, dbErr(op, err)
	}
	return n == 1, nil
}

// RecipientOf busca la dirección del mail (de recuperación o post compra)
// con ese id de Resend.
func (s *Store) RecipientOf(ctx context.Context, emailID string) (string, bool, error) {
	const op = "postgres.RecipientOf"
	var to string
	err := s.db.QueryRowContext(ctx, `SELECT recipient FROM recovery_emails WHERE provider_id = $1 AND provider_id <> ''
 UNION ALL SELECT recipient FROM purchase_mails WHERE provider_id = $1 AND provider_id <> '' LIMIT 1`, emailID).Scan(&to)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, dbErr(op, err)
	}
	return to, true, nil
}

// MailResults cruza los mails que salieron con sus avisos.
func (s *Store) MailResults(ctx context.Context, since time.Time, limit int) ([]mailevent.Result, error) {
	const op = "postgres.MailResults"
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.checkout_id, r.subject, r.coupon_code, r.sent_at,
  min(m.occurred_at) FILTER (WHERE m.kind = 'delivered'),
  min(m.occurred_at) FILTER (WHERE m.kind = 'opened'), count(m.event_id) FILTER (WHERE m.kind = 'opened'),
  min(m.occurred_at) FILTER (WHERE m.kind = 'clicked'), count(m.event_id) FILTER (WHERE m.kind = 'clicked'),
  min(m.occurred_at) FILTER (WHERE m.kind = 'bounced'), coalesce(max(m.bounce_type) FILTER (WHERE m.kind = 'bounced'), ''),
  min(m.occurred_at) FILTER (WHERE m.kind = 'complained')
 FROM recovery_emails r LEFT JOIN mail_events m ON m.email_id = r.provider_id
 WHERE r.provider_id <> '' AND r.sent_at >= $1
 GROUP BY r.id ORDER BY r.sent_at DESC, r.id DESC LIMIT $2`, since, limit)
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	var out []mailevent.Result
	for rows.Next() {
		var (
			r                                           mailevent.Result
			delivered, open, click, bounced, complained sql.NullTime
		)
		if err := rows.Scan(&r.RecoveryEmailID, &r.CheckoutID, &r.Subject, &r.CouponCode, &r.SentAt,
			&delivered, &open, &r.Opens, &click, &r.Clicks, &bounced, &r.BounceType, &complained); err != nil {
			return nil, dbErr(op, err)
		}
		r.DeliveredAt, r.FirstOpenAt, r.FirstClickAt = delivered.Time, open.Time, click.Time
		r.BouncedAt, r.ComplainedAt = bounced.Time, complained.Time
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(op, err)
	}
	return out, nil
}
