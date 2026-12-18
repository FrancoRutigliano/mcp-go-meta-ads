package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

var _ ports.PurchaseMailStore = (*Store)(nil)

const purchaseTemplateColumns = `id, subject, body, status, created_at, approved_by, approved_at, stopped_by, stopped_at`

const purchaseMailColumns = `id, order_id, order_number, template_id, recipient, contact_name, (order_total * 100)::bigint,
 products, coupon_id, coupon_code, status, detail, created_at, sent_at, provider_id`

// CreatePurchaseTemplate guarda la plantilla pendiente.
func (s *Store) CreatePurchaseTemplate(ctx context.Context, t purchasemail.Template) (purchasemail.Template, error) {
	const op = "postgres.CreatePurchaseTemplate"
	err := s.db.QueryRowContext(ctx, `INSERT INTO purchase_mail_templates (subject, body, status, created_at)
 VALUES ($1, $2, $3, $4) RETURNING id`, t.Subject, t.Body, string(t.Status), t.CreatedAt).Scan(&t.ID)
	if err != nil {
		return purchasemail.Template{}, dbErr(op, err)
	}
	return t, nil
}

// GetPurchaseTemplate lee una plantilla por id.
func (s *Store) GetPurchaseTemplate(ctx context.Context, id int64) (purchasemail.Template, error) {
	const op = "postgres.GetPurchaseTemplate"
	row := s.db.QueryRowContext(ctx, `SELECT `+purchaseTemplateColumns+` FROM purchase_mail_templates WHERE id = $1`, id)
	t, err := scanPurchaseTemplate(row)
	if err != nil {
		return purchasemail.Template{}, notFound(op, err, fmt.Sprintf("la plantilla del mail post compra %d", id))
	}
	return t, nil
}

// ActivePurchaseTemplate es la plantilla activa, si hay.
func (s *Store) ActivePurchaseTemplate(ctx context.Context) (purchasemail.Template, bool, error) {
	const op = "postgres.ActivePurchaseTemplate"
	row := s.db.QueryRowContext(ctx, `SELECT `+purchaseTemplateColumns+` FROM purchase_mail_templates WHERE status = 'active'`)
	t, err := scanPurchaseTemplate(row)
	if errors.Is(err, sql.ErrNoRows) {
		return purchasemail.Template{}, false, nil
	}
	if err != nil {
		return purchasemail.Template{}, false, dbErr(op, err)
	}
	return t, true, nil
}

// ActivatePurchaseTemplate reemplaza la activa por t en una transacción.
func (s *Store) ActivatePurchaseTemplate(ctx context.Context, t purchasemail.Template) error {
	const op = "postgres.ActivatePurchaseTemplate"
	return s.withTx(ctx, op, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE purchase_mail_templates SET status = 'replaced' WHERE status = 'active'`); err != nil {
			return dbErr(op, err)
		}
		res, err := tx.ExecContext(ctx, `UPDATE purchase_mail_templates SET status = 'active', approved_by = $1, approved_at = $2
 WHERE id = $3 AND status = 'pending'`, t.ApprovedBy, t.ApprovedAt, t.ID)
		if err != nil {
			return dbErr(op, err)
		}
		return expectOne(op, res)
	})
}

// StopPurchaseTemplate apaga t si sigue activa.
func (s *Store) StopPurchaseTemplate(ctx context.Context, t purchasemail.Template) error {
	const op = "postgres.StopPurchaseTemplate"
	res, err := s.db.ExecContext(ctx, `UPDATE purchase_mail_templates SET status = 'stopped', stopped_by = $1, stopped_at = $2
 WHERE id = $3 AND status = 'active'`, t.StoppedBy, t.StoppedAt, t.ID)
	if err != nil {
		return dbErr(op, err)
	}
	return expectOne(op, res)
}

// ClaimPurchaseMail guarda el mail del pedido si el pedido no tenía uno.
// Un mail que va a salir ("sending") necesita lugar en el cupo de post
// compra (g): si no hay, mailquota.ErrNoRoom y no se guarda nada. Uno
// omitido no gasta cupo.
func (s *Store) ClaimPurchaseMail(ctx context.Context, m purchasemail.Mail, g mailquota.Gate) (purchasemail.Mail, bool, error) {
	const op = "postgres.ClaimPurchaseMail"
	products, err := encodeItems(m.Items)
	if err != nil {
		return purchasemail.Mail{}, false, dbErr(op, err)
	}
	var claimed bool
	err = s.withTx(ctx, op, func(tx *sql.Tx) error {
		// Un pedido que ya tiene mail no gasta cupo ni corta la pasada.
		var taken bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM purchase_mails WHERE order_id = $1)`, m.OrderID).Scan(&taken); err != nil {
			return dbErr(op, err)
		}
		if taken {
			return nil
		}
		if m.Status == purchasemail.StatusSending {
			if err := admitMail(ctx, tx, op, g); err != nil {
				return err
			}
		}
		// Sólo con la plantilla todavía activa: si Franco la apagó o la
		// reemplazó durante la pasada, el pedido no se toma.
		err := tx.QueryRowContext(ctx, `INSERT INTO purchase_mails
 (order_id, order_number, template_id, recipient, contact_name, order_total, products, coupon_id, coupon_code, status, detail, created_at)
 SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
 WHERE EXISTS (SELECT 1 FROM purchase_mail_templates WHERE id = $3 AND status = 'active')
 ON CONFLICT (order_id) DO NOTHING RETURNING id`,
			m.OrderID, m.OrderNumber, m.TemplateID, m.To, m.ContactName, numeric(domain.Money{Cents: m.Total}), products,
			m.CouponID, m.CouponCode, string(m.Status), m.Detail, m.CreatedAt).Scan(&m.ID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil
		case err != nil:
			return dbErr(op, err)
		}
		claimed = true
		return nil
	})
	if err != nil || !claimed {
		return purchasemail.Mail{}, false, err
	}
	return m, true, nil
}

// ReleasePurchaseMail borra el mail del pedido si sigue "sending": el mail
// seguro no salió y el pedido vuelve a la fila para la pasada siguiente.
func (s *Store) ReleasePurchaseMail(ctx context.Context, id int64) error {
	const op = "postgres.ReleasePurchaseMail"
	res, err := s.db.ExecContext(ctx, `DELETE FROM purchase_mails WHERE id = $1 AND status = 'sending'`, id)
	if err != nil {
		return dbErr(op, err)
	}
	return expectOne(op, res)
}

// UpdatePurchaseMail guarda el estado nuevo sólo si sigue en from.
func (s *Store) UpdatePurchaseMail(ctx context.Context, m purchasemail.Mail, from purchasemail.Status) error {
	const op = "postgres.UpdatePurchaseMail"
	res, err := s.db.ExecContext(ctx, `UPDATE purchase_mails SET status = $1, detail = $2, coupon_id = $3, coupon_code = $4,
 sent_at = $5, provider_id = $6 WHERE id = $7 AND status = $8`,
		string(m.Status), m.Detail, m.CouponID, m.CouponCode, m.SentAt, m.ProviderID, m.ID, string(from))
	if err != nil {
		return dbErr(op, err)
	}
	return expectOne(op, res)
}

// GetPurchaseMail lee un mail post compra por id.
func (s *Store) GetPurchaseMail(ctx context.Context, id int64) (purchasemail.Mail, error) {
	const op = "postgres.GetPurchaseMail"
	m, err := scanPurchaseMail(s.db.QueryRowContext(ctx, `SELECT `+purchaseMailColumns+` FROM purchase_mails WHERE id = $1`, id))
	if err != nil {
		return purchasemail.Mail{}, notFound(op, err, fmt.Sprintf("el mail post compra %d", id))
	}
	return m, nil
}

// RecentPurchaseMails son los últimos limit mails.
func (s *Store) RecentPurchaseMails(ctx context.Context, limit int) ([]purchasemail.Mail, error) {
	const op = "postgres.RecentPurchaseMails"
	rows, err := s.db.QueryContext(ctx, `SELECT `+purchaseMailColumns+` FROM purchase_mails ORDER BY created_at DESC, id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	var out []purchasemail.Mail
	for rows.Next() {
		m, err := scanPurchaseMail(rows)
		if err != nil {
			return nil, dbErr(op, err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(op, err)
	}
	return out, nil
}

func expectOne(op string, res sql.Result) error {
	n, err := affected(op, res)
	if err != nil {
		return err
	}
	if n != 1 {
		return registry.ErrConflict
	}
	return nil
}

func scanPurchaseTemplate(row rowScanner) (purchasemail.Template, error) {
	var (
		t      purchasemail.Template
		status string
	)
	if err := row.Scan(&t.ID, &t.Subject, &t.Body, &status, &t.CreatedAt, &t.ApprovedBy, &t.ApprovedAt, &t.StoppedBy, &t.StoppedAt); err != nil {
		return purchasemail.Template{}, err
	}
	t.Status = purchasemail.TemplateStatus(status)
	return t, nil
}

func scanPurchaseMail(row rowScanner) (purchasemail.Mail, error) {
	var (
		m        purchasemail.Mail
		status   string
		products []byte
	)
	err := row.Scan(&m.ID, &m.OrderID, &m.OrderNumber, &m.TemplateID, &m.To, &m.ContactName, &m.Total,
		&products, &m.CouponID, &m.CouponCode, &status, &m.Detail, &m.CreatedAt, &m.SentAt, &m.ProviderID)
	if err != nil {
		return purchasemail.Mail{}, err
	}
	if m.Items, err = decodeItems(products); err != nil {
		return purchasemail.Mail{}, err
	}
	m.Status = purchasemail.Status(status)
	return m, nil
}
