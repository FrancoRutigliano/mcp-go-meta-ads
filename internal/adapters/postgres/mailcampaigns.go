package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/customer"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
)

// Campañas de mail (DECISIONES.md #62). Las fechas se guardan como DATE: el
// servicio las pasa a la zona de la cuenta con Campaign.InLocation.

const (
	dateLayout             = "2006-01-02"
	campaignRecipientBatch = 500
	mailCampaignColumns    = `id, name, variable, versions, segment, start_date, skip_dates, daily_limit, button_text,
 button_url, coupon_valid_days, coupon_end, status, detail, created_at, approved_by, approved_at, stopped_by, stopped_at, recipients`
)

type offerJSON struct {
	Kind     string `json:"kind"`
	Percent  int    `json:"percent"`
	Code     string `json:"code"`
	CouponID int64  `json:"coupon_id"`
}

type versionJSON struct {
	Label      string    `json:"label"`
	Subject    string    `json:"subject"`
	Body       string    `json:"body"`
	ProductIDs []int64   `json:"product_ids"`
	Offer      offerJSON `json:"offer"`
	SendHour   int       `json:"send_hour"`
	ImageKey   string    `json:"image_key,omitempty"`
	ImageAlt   string    `json:"image_alt,omitempty"`
}

type segmentJSON struct {
	MinOrders        *int `json:"min_orders,omitempty"`
	MaxOrders        *int `json:"max_orders,omitempty"`
	BoughtWithinDays *int `json:"bought_within_days,omitempty"`
	NotBoughtInDays  *int `json:"not_bought_in_days,omitempty"`
	MostRecent       int  `json:"most_recent,omitempty"`
}

func encodeVersions(vs []mailcampaign.Version) ([]byte, error) {
	out := make([]versionJSON, len(vs))
	for i, v := range vs {
		out[i] = versionJSON{Label: v.Label, Subject: v.Subject, Body: v.Body, ProductIDs: append([]int64{}, v.ProductIDs...),
			Offer:    offerJSON{Kind: string(v.Offer.Kind), Percent: v.Offer.Percent, Code: v.Offer.Code, CouponID: v.Offer.CouponID},
			SendHour: v.SendHour, ImageKey: v.ImageKey, ImageAlt: v.ImageAlt}
	}
	return json.Marshal(out)
}

func decodeVersions(raw []byte) ([]mailcampaign.Version, error) {
	var in []versionJSON
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	out := make([]mailcampaign.Version, len(in))
	for i, v := range in {
		out[i] = mailcampaign.Version{Label: v.Label, Subject: v.Subject, Body: v.Body, ProductIDs: v.ProductIDs,
			Offer:    mailcampaign.Offer{Kind: mailcampaign.OfferKind(v.Offer.Kind), Percent: v.Offer.Percent, Code: v.Offer.Code, CouponID: v.Offer.CouponID},
			SendHour: v.SendHour, ImageKey: v.ImageKey, ImageAlt: v.ImageAlt}
	}
	return out, nil
}

func encodeDates(ds []time.Time) ([]byte, error) {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.Format(dateLayout)
	}
	return json.Marshal(out)
}

func decodeDates(raw []byte) ([]time.Time, error) {
	var in []string
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	out := make([]time.Time, len(in))
	for i, s := range in {
		d, err := time.Parse(dateLayout, s)
		if err != nil {
			return nil, err
		}
		out[i] = d
	}
	return out, nil
}

func optionalDate(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Format(dateLayout)
}

// CreateMailCampaign guarda la campaña pendiente.
func (s *Store) CreateMailCampaign(ctx context.Context, c mailcampaign.Campaign) (mailcampaign.Campaign, error) {
	const op = "postgres.CreateMailCampaign"
	versions, err := encodeVersions(c.Versions)
	if err != nil {
		return mailcampaign.Campaign{}, dbErr(op, err)
	}
	seg := c.Segment
	segment, err := json.Marshal(segmentJSON{MinOrders: seg.MinOrders, MaxOrders: seg.MaxOrders,
		BoughtWithinDays: seg.BoughtWithinDays, NotBoughtInDays: seg.NotBoughtInDays, MostRecent: seg.MostRecent})
	if err != nil {
		return mailcampaign.Campaign{}, dbErr(op, err)
	}
	skips, err := encodeDates(c.SkipDates)
	if err != nil {
		return mailcampaign.Campaign{}, dbErr(op, err)
	}
	err = s.db.QueryRowContext(ctx, `INSERT INTO mail_campaigns (name, variable, versions, segment, start_date, skip_dates,
 daily_limit, button_text, button_url, coupon_valid_days, status, created_at)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING id`,
		c.Name, string(c.Variable), versions, segment, c.StartDate.Format(dateLayout), skips, c.DailyLimit, c.ButtonText,
		c.ButtonURL, c.CouponValidDays, string(c.Status), c.CreatedAt).Scan(&c.ID)
	if err != nil {
		return mailcampaign.Campaign{}, dbErr(op, err)
	}
	return c, nil
}

// GetMailCampaign lee una campaña.
func (s *Store) GetMailCampaign(ctx context.Context, id int64) (mailcampaign.Campaign, error) {
	const op = "postgres.GetMailCampaign"
	c, err := scanMailCampaign(s.db.QueryRowContext(ctx, `SELECT `+mailCampaignColumns+` FROM mail_campaigns WHERE id = $1`, id))
	if err != nil {
		return mailcampaign.Campaign{}, notFound(op, err, fmt.Sprintf("la campaña de mail %d", id))
	}
	return c, nil
}

// ListMailCampaigns son las últimas campañas.
func (s *Store) ListMailCampaigns(ctx context.Context, limit int) ([]mailcampaign.Campaign, error) {
	return s.queryMailCampaigns(ctx, "postgres.ListMailCampaigns",
		`SELECT `+mailCampaignColumns+` FROM mail_campaigns ORDER BY id DESC LIMIT $1`, limit)
}

// SendingMailCampaigns son las que siguen saliendo.
func (s *Store) SendingMailCampaigns(ctx context.Context) ([]mailcampaign.Campaign, error) {
	return s.queryMailCampaigns(ctx, "postgres.SendingMailCampaigns",
		`SELECT `+mailCampaignColumns+` FROM mail_campaigns WHERE status = 'sending' ORDER BY id`)
}

func (s *Store) queryMailCampaigns(ctx context.Context, op, query string, args ...any) ([]mailcampaign.Campaign, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	var out []mailcampaign.Campaign
	for rows.Next() {
		c, err := scanMailCampaign(rows)
		if err != nil {
			return nil, dbErr(op, err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(op, err)
	}
	return out, nil
}

func scanMailCampaign(row rowScanner) (mailcampaign.Campaign, error) {
	var (
		c                        mailcampaign.Campaign
		variable, status         string
		versions, segment, skips []byte
		couponEnd                sql.NullTime
	)
	err := row.Scan(&c.ID, &c.Name, &variable, &versions, &segment, &c.StartDate, &skips, &c.DailyLimit, &c.ButtonText,
		&c.ButtonURL, &c.CouponValidDays, &couponEnd, &status, &c.Detail, &c.CreatedAt, &c.ApprovedBy, &c.ApprovedAt,
		&c.StoppedBy, &c.StoppedAt, &c.Recipients)
	if err != nil {
		return mailcampaign.Campaign{}, err
	}
	if c.Versions, err = decodeVersions(versions); err != nil {
		return mailcampaign.Campaign{}, err
	}
	var seg segmentJSON
	if err := json.Unmarshal(segment, &seg); err != nil {
		return mailcampaign.Campaign{}, err
	}
	c.Segment = mailcampaign.Segment{MinOrders: seg.MinOrders, MaxOrders: seg.MaxOrders,
		BoughtWithinDays: seg.BoughtWithinDays, NotBoughtInDays: seg.NotBoughtInDays, MostRecent: seg.MostRecent}
	if c.SkipDates, err = decodeDates(skips); err != nil {
		return mailcampaign.Campaign{}, err
	}
	if couponEnd.Valid {
		end := couponEnd.Time
		c.CouponEnd = &end
	}
	c.Variable, c.Status = mailcampaign.Variable(variable), mailcampaign.Status(status)
	return c, nil
}

// CampaignAudience es el grupo de hoy, de la compra más nueva a la más vieja.
func (s *Store) CampaignAudience(ctx context.Context, seg mailcampaign.Segment, mailedSince, now time.Time) ([]mailcampaign.Recipient, error) {
	const op = "postgres.CampaignAudience"
	where, args := customerWhere(customer.Filter{MinOrders: seg.MinOrders, MaxOrders: seg.MaxOrders,
		BoughtWithinDays: seg.BoughtWithinDays, NotBoughtInDays: seg.NotBoughtInDays, OnlyMarketing: true}, now)
	limit := mailcampaign.MaxRecipients + 1 // uno de más avisa que el grupo pasa el máximo
	if seg.MostRecent > 0 {
		limit = seg.MostRecent
	}
	args = append(args, mailedSince, limit)
	n := len(args)
	rows, err := s.db.QueryContext(ctx, `SELECT c.id, c.email, c.name FROM customers c
 WHERE `+where+` AND c.email <> ''
 AND NOT EXISTS (SELECT 1 FROM email_unsubscribes u WHERE u.address = c.email)
 AND NOT EXISTS (SELECT 1 FROM mail_campaign_recipients r WHERE r.customer_id = c.id
   AND (r.status IN ('pending','sending') OR (r.status IN ('sent','uncertain') AND r.claimed_at >= $`+fmt.Sprint(n-1)+`)))
 ORDER BY c.last_paid_at DESC NULLS LAST, c.id LIMIT $`+fmt.Sprint(n), args...)
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	var out []mailcampaign.Recipient
	for rows.Next() {
		var (
			r    mailcampaign.Recipient
			name string
		)
		if err := rows.Scan(&r.CustomerID, &r.Email, &name); err != nil {
			return nil, dbErr(op, err)
		}
		r.FirstName = customer.FirstName(name)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(op, err)
	}
	return out, nil
}

// StartMailCampaign aprueba la campaña y guarda su grupo, todo junto.
func (s *Store) StartMailCampaign(ctx context.Context, c mailcampaign.Campaign, rs []mailcampaign.Recipient) error {
	const op = "postgres.StartMailCampaign"
	versions, err := encodeVersions(c.Versions)
	if err != nil {
		return dbErr(op, err)
	}
	return s.withTx(ctx, op, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE mail_campaigns SET status = 'sending', versions = $2, coupon_end = $3,
 approved_by = $4, approved_at = $5, recipients = $6 WHERE id = $1 AND status = 'pending'`,
			c.ID, versions, optionalDate(c.CouponEnd), c.ApprovedBy, c.ApprovedAt, len(rs))
		if err != nil {
			return dbErr(op, err)
		}
		if err := expectOne(op, res); err != nil {
			return err
		}
		for start := 0; start < len(rs); start += campaignRecipientBatch {
			if err := insertCampaignRecipients(ctx, tx, c.ID, rs[start:min(start+campaignRecipientBatch, len(rs))]); err != nil {
				return dbErr(op, err)
			}
		}
		return nil
	})
}

func insertCampaignRecipients(ctx context.Context, tx *sql.Tx, campaignID int64, rs []mailcampaign.Recipient) error {
	const cols = 5
	values := make([]string, 0, len(rs))
	args := make([]any, 0, len(rs)*cols)
	for i, r := range rs {
		n := i * cols
		values = append(values, fmt.Sprintf("($%d::bigint,$%d::bigint,$%d::text,$%d::text,$%d::text,'pending')", n+1, n+2, n+3, n+4, n+5))
		args = append(args, campaignID, r.CustomerID, r.Email, r.FirstName, r.Version)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO mail_campaign_recipients (campaign_id, customer_id, recipient, first_name, version, status)
 VALUES `+strings.Join(values, ","), args...)
	return err
}

// StopMailCampaign frena la campaña y deja sin salir a los que esperaban.
func (s *Store) StopMailCampaign(ctx context.Context, c mailcampaign.Campaign) error {
	const op = "postgres.StopMailCampaign"
	return s.withTx(ctx, op, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, campaignSendLock); err != nil {
			return dbErr(op, err)
		}
		res, err := tx.ExecContext(ctx, `UPDATE mail_campaigns SET status = 'stopped', stopped_by = $2, stopped_at = $3, detail = $4
 WHERE id = $1 AND status = 'sending'`, c.ID, c.StoppedBy, c.StoppedAt, c.Detail)
		if err != nil {
			return dbErr(op, err)
		}
		if err := expectOne(op, res); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE mail_campaign_recipients SET status = 'skipped', detail = 'la campaña se frenó'
 WHERE campaign_id = $1 AND status = 'pending'`, c.ID)
		if err != nil {
			return dbErr(op, err)
		}
		return nil
	})
}

// FinishMailCampaign la da por terminada si no queda nadie esperando.
func (s *Store) FinishMailCampaign(ctx context.Context, id int64) (bool, error) {
	const op = "postgres.FinishMailCampaign"
	res, err := s.db.ExecContext(ctx, `UPDATE mail_campaigns SET status = 'done' WHERE id = $1 AND status = 'sending'
 AND NOT EXISTS (SELECT 1 FROM mail_campaign_recipients WHERE campaign_id = $1 AND status IN ('pending','sending'))`, id)
	if err != nil {
		return false, dbErr(op, err)
	}
	n, err := affected(op, res)
	return n == 1, err
}
