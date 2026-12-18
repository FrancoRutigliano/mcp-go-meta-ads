package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

var _ ports.RecoveryStore = (*Store)(nil)

const uniqueViolation = "23505"

const recoveryColumns = `id, checkout_id, recipient, contact_name, subject, body, coupon_percent, coupon_id, coupon_code, checkout_url,
 (checkout_subtotal * 100)::bigint, (checkout_shipping * 100)::bigint, (checkout_total * 100)::bigint, products, status, created_at, approved_by, approved_at, attempted_at, sent_at,
 provider_id, detail`

// CreateRecoveryEmail guarda la propuesta pendiente.
func (s *Store) CreateRecoveryEmail(ctx context.Context, e recovery.Email) (recovery.Email, error) {
	const op = "postgres.CreateRecoveryEmail"
	products, err := encodeItems(e.Items)
	if err != nil {
		return recovery.Email{}, dbErr(op, err)
	}
	err = s.db.QueryRowContext(ctx, `INSERT INTO recovery_emails
 (checkout_id, recipient, contact_name, subject, body, coupon_percent, coupon_id, coupon_code, checkout_url,
  checkout_subtotal, checkout_shipping, checkout_total, products, status, created_at)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15) RETURNING id`,
		e.CheckoutID, e.To, e.ContactName, e.Subject, e.Body, e.CouponPercent, e.CouponID, e.CouponCode, e.CheckoutURL,
		numeric(domain.Money{Cents: e.CheckoutSubtotal}), numeric(domain.Money{Cents: e.CheckoutShipping}),
		numeric(domain.Money{Cents: e.CheckoutTotal}), products, string(e.Status), e.CreatedAt).Scan(&e.ID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return recovery.Email{}, recovery.ErrAlreadyProposed
	}
	if err != nil {
		return recovery.Email{}, dbErr(op, err)
	}
	return e, nil
}

// GetRecoveryEmail lee un mail por id.
func (s *Store) GetRecoveryEmail(ctx context.Context, id int64) (recovery.Email, error) {
	const op = "postgres.GetRecoveryEmail"
	row := s.db.QueryRowContext(ctx, `SELECT `+recoveryColumns+` FROM recovery_emails WHERE id = $1`, id)
	e, err := scanRecoveryEmail(row)
	if err != nil {
		return recovery.Email{}, notFound(op, err, fmt.Sprintf("el mail de recuperación %d", id))
	}
	return e, nil
}

// BlockingRecoveryEmail devuelve el mail del carrito que impide proponer otro.
func (s *Store) BlockingRecoveryEmail(ctx context.Context, checkoutID int64) (recovery.Email, bool, error) {
	const op = "postgres.BlockingRecoveryEmail"
	row := s.db.QueryRowContext(ctx, `SELECT `+recoveryColumns+` FROM recovery_emails
 WHERE checkout_id = $1 AND status IN ('pending','sending','sent','uncertain','skipped')`, checkoutID)
	e, err := scanRecoveryEmail(row)
	if errors.Is(err, sql.ErrNoRows) {
		return recovery.Email{}, false, nil
	}
	if err != nil {
		return recovery.Email{}, false, dbErr(op, err)
	}
	return e, true, nil
}

// PendingRecoveryEmails son los mails pendientes creados antes de until, del
// más viejo al más nuevo (aprobación por lote).
func (s *Store) PendingRecoveryEmails(ctx context.Context, until time.Time, limit int) ([]recovery.Email, error) {
	const op = "postgres.PendingRecoveryEmails"
	rows, err := s.db.QueryContext(ctx, `SELECT `+recoveryColumns+` FROM recovery_emails
 WHERE status = 'pending' AND created_at < $1 ORDER BY created_at, id LIMIT $2`, until, limit)
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	var out []recovery.Email
	for rows.Next() {
		e, err := scanRecoveryEmail(rows)
		if err != nil {
			return nil, dbErr(op, err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(op, err)
	}
	return out, nil
}

// UpdateRecoveryEmail guarda el estado nuevo sólo si sigue en from.
func (s *Store) UpdateRecoveryEmail(ctx context.Context, e recovery.Email, from recovery.Status) error {
	return updateRecoveryEmail(ctx, s.db, "postgres.UpdateRecoveryEmail", e, from)
}

// ClaimRecoveryEmail pasa e de pendiente a "sending" si hay lugar en el
// cupo de mails de carrito (g). mailquota.ErrNoRoom si no lo hay;
// registry.ErrConflict si ya no estaba pendiente.
func (s *Store) ClaimRecoveryEmail(ctx context.Context, e recovery.Email, g mailquota.Gate) error {
	const op = "postgres.ClaimRecoveryEmail"
	return s.withTx(ctx, op, func(tx *sql.Tx) error {
		if err := admitMail(ctx, tx, op, g); err != nil {
			return err
		}
		return updateRecoveryEmail(ctx, tx, op, e, recovery.StatusPending)
	})
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func updateRecoveryEmail(ctx context.Context, db execer, op string, e recovery.Email, from recovery.Status) error {
	res, err := db.ExecContext(ctx, `UPDATE recovery_emails SET status = $1, approved_by = $2, approved_at = $3,
 attempted_at = $4, sent_at = $5, provider_id = $6, detail = $7, coupon_id = $8, coupon_code = $9
 WHERE id = $10 AND status = $11`,
		string(e.Status), e.ApprovedBy, e.ApprovedAt, e.AttemptedAt, e.SentAt, e.ProviderID, e.Detail,
		e.CouponID, e.CouponCode, e.ID, string(from))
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

// IsUnsubscribed dice si la dirección se dio de baja.
func (s *Store) IsUnsubscribed(ctx context.Context, address string) (bool, error) {
	const op = "postgres.IsUnsubscribed"
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM email_unsubscribes WHERE address = $1)`, address).Scan(&exists)
	if err != nil {
		return false, dbErr(op, err)
	}
	return exists, nil
}

// Unsubscribe registra la baja. Repetirla no cambia la fecha original.
func (s *Store) Unsubscribe(ctx context.Context, address string, at time.Time) error {
	const op = "postgres.Unsubscribe"
	_, err := s.db.ExecContext(ctx, `INSERT INTO email_unsubscribes (address, unsubscribed_at) VALUES ($1, $2)
 ON CONFLICT (address) DO NOTHING`, address, at)
	if err != nil {
		return dbErr(op, err)
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRecoveryEmail(row rowScanner) (recovery.Email, error) {
	var (
		e        recovery.Email
		status   string
		products []byte
	)
	err := row.Scan(&e.ID, &e.CheckoutID, &e.To, &e.ContactName, &e.Subject, &e.Body, &e.CouponPercent, &e.CouponID, &e.CouponCode, &e.CheckoutURL,
		&e.CheckoutSubtotal, &e.CheckoutShipping, &e.CheckoutTotal, &products, &status, &e.CreatedAt, &e.ApprovedBy, &e.ApprovedAt, &e.AttemptedAt, &e.SentAt,
		&e.ProviderID, &e.Detail)
	if err != nil {
		return recovery.Email{}, err
	}
	if e.Items, err = decodeItems(products); err != nil {
		return recovery.Email{}, err
	}
	e.Status = recovery.Status(status)
	return e, nil
}

// itemRow es un producto del carrito guardado en la columna products.
type itemRow struct {
	ProductID  int64  `json:"product_id"`
	VariantID  int64  `json:"variant_id,omitempty"`
	Name       string `json:"name"`
	Variant    string `json:"variant,omitempty"`
	Quantity   int    `json:"quantity"`
	PriceCents int64  `json:"price_cents"`
	ImageURL   string `json:"image_url,omitempty"`
}

func encodeItems(items []recovery.Item) (string, error) {
	rows := make([]itemRow, 0, len(items))
	for _, it := range items {
		rows = append(rows, itemRow{ProductID: it.ProductID, VariantID: it.VariantID, Name: it.Name, Variant: it.Variant,
			Quantity: it.Quantity, PriceCents: it.Price.Cents, ImageURL: it.ImageURL})
	}
	b, err := json.Marshal(rows)
	return string(b), err
}

// decodeItems lee los productos. Antes de la migración 00007 se guardaban
// sólo los nombres: esas filas se leen como productos sin precio ni foto.
func decodeItems(raw []byte) ([]recovery.Item, error) {
	var rows []itemRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		var names []string
		if json.Unmarshal(raw, &names) != nil {
			return nil, fmt.Errorf("productos ilegibles: %w", err)
		}
		items := make([]recovery.Item, 0, len(names))
		for _, n := range names {
			items = append(items, recovery.Item{Name: n})
		}
		return items, nil
	}
	items := make([]recovery.Item, 0, len(rows))
	for _, r := range rows {
		items = append(items, recovery.Item{ProductID: r.ProductID, VariantID: r.VariantID, Name: r.Name, Variant: r.Variant,
			Quantity: r.Quantity, Price: domain.Money{Cents: r.PriceCents}, ImageURL: r.ImageURL})
	}
	return items, nil
}
