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

// RecipientOf busca la dirección del mail (de recuperación, post compra o
// campaña) con ese id de Resend.
func (s *Store) RecipientOf(ctx context.Context, emailID string) (string, bool, error) {
	const op = "postgres.RecipientOf"
	var to string
	err := s.db.QueryRowContext(ctx, `SELECT recipient FROM recovery_emails WHERE provider_id = $1 AND provider_id <> ''
 UNION ALL SELECT recipient FROM purchase_mails WHERE provider_id = $1 AND provider_id <> ''
 UNION ALL SELECT recipient FROM mail_campaign_recipients WHERE provider_id = $1 AND provider_id <> '' LIMIT 1`, emailID).Scan(&to)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, dbErr(op, err)
	}
	return to, true, nil
}

// mailResultsQuery junta los tres mails que salieron y les pega sus avisos.
const mailResultsQuery = `WITH sent AS (
  SELECT 'carrito' AS kind, r.id, r.checkout_id, 0::bigint AS order_number, 0::bigint AS campaign_id, '' AS version,
    r.subject, r.coupon_code, r.sent_at, r.provider_id
  FROM recovery_emails r WHERE r.provider_id <> '' AND r.sent_at >= $1
  UNION ALL
  SELECT 'post_compra', p.id, 0, p.order_number, 0, '', t.subject, p.coupon_code, p.sent_at, p.provider_id
  FROM purchase_mails p JOIN purchase_mail_templates t ON t.id = p.template_id
  WHERE p.provider_id <> '' AND p.sent_at >= $1
  UNION ALL
  SELECT 'campana', cr.id, 0, 0, cr.campaign_id, cr.version,
    coalesce(v.elem->>'subject', ''), coalesce(v.elem->'offer'->>'code', ''), cr.sent_at, cr.provider_id
  FROM mail_campaign_recipients cr JOIN mail_campaigns c ON c.id = cr.campaign_id
  LEFT JOIN LATERAL (SELECT e AS elem FROM jsonb_array_elements(c.versions) e WHERE e->>'label' = cr.version LIMIT 1) v ON true
  WHERE cr.provider_id <> '' AND cr.sent_at >= $1
)
SELECT s.kind, s.id, s.checkout_id, s.order_number, s.campaign_id, s.version, s.subject, s.coupon_code, s.sent_at,
  min(m.occurred_at) FILTER (WHERE m.kind = 'delivered'),
  min(m.occurred_at) FILTER (WHERE m.kind = 'opened'), count(m.event_id) FILTER (WHERE m.kind = 'opened'),
  min(m.occurred_at) FILTER (WHERE m.kind = 'clicked'), count(m.event_id) FILTER (WHERE m.kind = 'clicked'),
  min(m.occurred_at) FILTER (WHERE m.kind = 'bounced'), coalesce(max(m.bounce_type) FILTER (WHERE m.kind = 'bounced'), ''),
  min(m.occurred_at) FILTER (WHERE m.kind = 'complained')
FROM sent s LEFT JOIN mail_events m ON m.email_id = s.provider_id
WHERE $2 = '' OR s.kind = $2
GROUP BY s.kind, s.id, s.checkout_id, s.order_number, s.campaign_id, s.version, s.subject, s.coupon_code, s.sent_at
ORDER BY s.sent_at DESC, s.kind, s.id DESC LIMIT $3`

// MailResults cruza los mails que salieron con sus avisos.
func (s *Store) MailResults(ctx context.Context, since time.Time, kind mailevent.MailKind, limit int) ([]mailevent.Result, error) {
	const op = "postgres.MailResults"
	rows, err := s.db.QueryContext(ctx, mailResultsQuery, since, string(kind), limit)
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	var out []mailevent.Result
	for rows.Next() {
		var (
			r                                           mailevent.Result
			kindText                                    string
			delivered, open, click, bounced, complained sql.NullTime
		)
		if err := rows.Scan(&kindText, &r.MailID, &r.CheckoutID, &r.OrderNumber, &r.CampaignID, &r.Version, &r.Subject, &r.CouponCode,
			&r.SentAt, &delivered, &open, &r.Opens, &click, &r.Clicks, &bounced, &r.BounceType, &complained); err != nil {
			return nil, dbErr(op, err)
		}
		r.Kind = mailevent.MailKind(kindText)
		r.DeliveredAt, r.FirstOpenAt, r.FirstClickAt = delivered.Time, open.Time, click.Time
		r.BouncedAt, r.ComplainedAt = bounced.Time, complained.Time
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(op, err)
	}
	return out, nil
}
