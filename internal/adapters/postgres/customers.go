package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/customer"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

var _ ports.CustomerStore = (*Store)(nil)

// customerBatch son las filas por INSERT: 10 columnas por fila quedan muy
// lejos del tope de 65.535 parámetros de Postgres.
const customerBatch = 500

// redactedDetail es lo que queda en un mail pendiente de quien pidió borrar
// sus datos.
const redactedDetail = "no salió: la persona pidió borrar sus datos"

// syncRetention es cuánto se guardan las corridas de la copia.
const syncRetention = 90 * 24 * time.Hour

// redactRecovery borra de un mail de carrito todo lo que lleva a la persona:
// la dirección, el nombre, el texto (puede nombrarla) y el link a su carrito.
// Los productos y los resultados quedan: sin lo demás no son de nadie.
const redactRecovery = `UPDATE recovery_emails SET recipient = '', contact_name = '', subject = '', body = '', checkout_url = '',
 status = CASE WHEN status = 'pending' THEN 'skipped' ELSE status END,
 detail = CASE WHEN status = 'pending' THEN '` + redactedDetail + `' ELSE detail END`

// CustomerCount es cuántos clientes tiene la copia.
func (s *Store) CustomerCount(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM customers`).Scan(&n); err != nil {
		return 0, dbErr("postgres.CustomerCount", err)
	}
	return n, nil
}

// RedactedCustomerIDs son los clientes que no se vuelven a copiar.
func (s *Store) RedactedCustomerIDs(ctx context.Context) (map[int64]bool, error) {
	const op = "postgres.RedactedCustomerIDs"
	rows, err := s.db.QueryContext(ctx, `SELECT customer_id FROM customer_redactions`)
	if err != nil {
		return nil, dbErr(op, err)
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, dbErr(op, err)
		}
		out[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(op, err)
	}
	return out, nil
}

// ReplaceCustomers cambia la copia entera en una transacción: quien lee ve la
// copia vieja o la nueva, nunca una mezcla. El bloqueo de customer_redactions
// hace esperar a un borrado que llegue a mitad de camino hasta que la copia
// nueva esté guardada, y recién ahí lo borra.
func (s *Store) ReplaceCustomers(ctx context.Context, records []customer.Record, at time.Time) error {
	const op = "postgres.ReplaceCustomers"
	return s.withTx(ctx, op, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `LOCK TABLE customer_redactions IN SHARE MODE`); err != nil {
			return dbErr(op, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM customers`); err != nil {
			return dbErr(op, err)
		}
		for start := 0; start < len(records); start += customerBatch {
			end := min(start+customerBatch, len(records))
			if err := insertCustomers(ctx, tx, records[start:end], at); err != nil {
				return dbErr(op, err)
			}
		}
		return nil
	})
}

func insertCustomers(ctx context.Context, tx *sql.Tx, records []customer.Record, at time.Time) error {
	const cols = 10
	values := make([]string, 0, len(records))
	args := make([]any, 0, len(records)*cols)
	for i, r := range records {
		n := i * cols
		values = append(values, fmt.Sprintf(
			"($%d::bigint,$%d::text,$%d::text,$%d::boolean,$%d::integer,$%d::numeric,$%d::timestamptz,$%d::timestamptz,$%d::timestamptz,$%d::timestamptz)",
			n+1, n+2, n+3, n+4, n+5, n+6, n+7, n+8, n+9, n+10))
		args = append(args, r.ID, r.Name, r.Email, r.AcceptsMarketing, r.PaidOrders, numeric(r.Spent),
			r.FirstPaidAt, r.LastPaidAt, nullTime(r.CreatedAt), at)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO customers
 (id, name, email, accepts_marketing, paid_orders, spent, first_paid_at, last_paid_at, created_at, synced_at)
 SELECT v.* FROM (VALUES `+strings.Join(values, ",")+`)
 AS v (id, name, email, accepts_marketing, paid_orders, spent, first_paid_at, last_paid_at, created_at, synced_at)
 WHERE NOT EXISTS (SELECT 1 FROM customer_redactions r WHERE r.customer_id = v.id)`, args...)
	return err
}

func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// RecordCustomerSync guarda una corrida y borra las de hace más de 90 días.
func (s *Store) RecordCustomerSync(ctx context.Context, c customer.Sync) error {
	const op = "postgres.RecordCustomerSync"
	return s.withTx(ctx, op, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO customer_syncs
 (started_at, finished_at, ok, customers, paid_orders, detail) VALUES ($1,$2,$3,$4,$5,$6)`,
			c.StartedAt, c.FinishedAt, c.OK, c.Customers, c.PaidOrders, c.Detail); err != nil {
			return dbErr(op, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM customer_syncs WHERE finished_at < $1`,
			c.FinishedAt.Add(-syncRetention)); err != nil {
			return dbErr(op, err)
		}
		return nil
	})
}

const customerSyncColumns = `id, started_at, finished_at, ok, customers, paid_orders, detail`

// LastCustomerSync es la última corrida, buena o mala.
func (s *Store) LastCustomerSync(ctx context.Context) (customer.Sync, bool, error) {
	return s.oneCustomerSync(ctx, "postgres.LastCustomerSync",
		`SELECT `+customerSyncColumns+` FROM customer_syncs ORDER BY finished_at DESC, id DESC LIMIT 1`)
}

// LastGoodCustomerSync es la última corrida que salió bien.
func (s *Store) LastGoodCustomerSync(ctx context.Context) (customer.Sync, bool, error) {
	return s.oneCustomerSync(ctx, "postgres.LastGoodCustomerSync",
		`SELECT `+customerSyncColumns+` FROM customer_syncs WHERE ok ORDER BY finished_at DESC, id DESC LIMIT 1`)
}

func (s *Store) oneCustomerSync(ctx context.Context, op, query string) (customer.Sync, bool, error) {
	var c customer.Sync
	err := s.db.QueryRowContext(ctx, query).Scan(&c.ID, &c.StartedAt, &c.FinishedAt, &c.OK, &c.Customers, &c.PaidOrders, &c.Detail)
	if errors.Is(err, sql.ErrNoRows) {
		return customer.Sync{}, false, nil
	}
	if err != nil {
		return customer.Sync{}, false, dbErr(op, err)
	}
	c.StartedAt, c.FinishedAt = c.StartedAt.UTC(), c.FinishedAt.UTC()
	return c, true, nil
}

// CustomerOverview cuenta la copia entera y por días desde la última compra.
func (s *Store) CustomerOverview(ctx context.Context, now time.Time) (customer.Overview, error) {
	const op = "postgres.CustomerOverview"
	var o customer.Overview
	err := s.db.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE accepts_marketing),
 count(*) FILTER (WHERE paid_orders > 0), count(*) FILTER (WHERE paid_orders > 1), count(*) FILTER (WHERE paid_orders = 0)
 FROM customers`).Scan(&o.Customers, &o.WithMarketing, &o.Buyers, &o.RepeatBuyers, &o.NeverBought)
	if err != nil {
		return customer.Overview{}, dbErr(op, err)
	}
	for _, b := range customer.RecencyBuckets {
		where, args := []string{"last_paid_at <= $1"}, []any{now.AddDate(0, 0, -b.From)}
		if b.To > 0 {
			where, args = append(where, "last_paid_at > $2"), append(args, now.AddDate(0, 0, -b.To))
		}
		bucket := customer.Bucket{Label: b.Label}
		err := s.db.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE accepts_marketing) FROM customers WHERE `+
			strings.Join(where, " AND "), args...).Scan(&bucket.Customers, &bucket.WithMarketing)
		if err != nil {
			return customer.Overview{}, dbErr(op, err)
		}
		o.ByRecency = append(o.ByRecency, bucket)
	}
	return o, nil
}

// FindCustomers cuenta el grupo y trae los que más gastaron como ejemplo.
func (s *Store) FindCustomers(ctx context.Context, f customer.Filter, now time.Time) (customer.Segment, error) {
	const op = "postgres.FindCustomers"
	where, args := customerWhere(f, now)
	var seg customer.Segment
	err := s.db.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE accepts_marketing),
 COALESCE((sum(spent) * 100)::bigint, 0) FROM customers WHERE `+where, args...).
		Scan(&seg.Customers, &seg.WithMarketing, &seg.Spent.Cents)
	if err != nil {
		return customer.Segment{}, dbErr(op, err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, paid_orders, (spent * 100)::bigint, last_paid_at
 FROM customers WHERE `+where+fmt.Sprintf(` ORDER BY spent DESC, id LIMIT $%d`, len(args)+1), append(args, f.Examples())...)
	if err != nil {
		return customer.Segment{}, dbErr(op, err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			e    customer.Example
			name string
			last sql.NullTime
		)
		if err := rows.Scan(&e.CustomerID, &name, &e.PaidOrders, &e.Spent.Cents, &last); err != nil {
			return customer.Segment{}, dbErr(op, err)
		}
		e.FirstName = customer.FirstName(name)
		if last.Valid {
			t := last.Time.UTC()
			e.LastPaidAt = &t
		}
		seg.Examples = append(seg.Examples, e)
	}
	if err := rows.Err(); err != nil {
		return customer.Segment{}, dbErr(op, err)
	}
	return seg, nil
}

// customerWhere arma el filtro con parámetros: ningún valor va pegado al SQL.
func customerWhere(f customer.Filter, now time.Time) (string, []any) {
	where, args := []string{"true"}, []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if f.MinOrders != nil {
		add("paid_orders >= $%d", *f.MinOrders)
	}
	if f.MaxOrders != nil {
		add("paid_orders <= $%d", *f.MaxOrders)
	}
	if f.BoughtWithinDays != nil {
		add("last_paid_at >= $%d", now.AddDate(0, 0, -*f.BoughtWithinDays))
	}
	if f.NotBoughtInDays != nil {
		add("last_paid_at < $%d", now.AddDate(0, 0, -*f.NotBoughtInDays))
	}
	if f.OnlyMarketing {
		where = append(where, "accepts_marketing")
	}
	return strings.Join(where, " AND "), args
}

// RedactCustomer borra los datos de un cliente. Anotar el borrado primero
// hace esperar a una copia en curso (ver ReplaceCustomers).
func (s *Store) RedactCustomer(ctx context.Context, r customer.Redaction, at time.Time) error {
	const op = "postgres.RedactCustomer"
	if err := r.Validate(); err != nil {
		return domain.NewError(domain.KindInvalidInput, op, err)
	}
	email := strings.ToLower(strings.TrimSpace(r.Email))
	return s.withTx(ctx, op, func(tx *sql.Tx) error {
		steps := []struct {
			query string
			args  []any
		}{
			{`INSERT INTO customer_redactions (customer_id, redacted_at) VALUES ($1, $2) ON CONFLICT (customer_id) DO NOTHING`,
				[]any{r.CustomerID, at}},
			{`DELETE FROM customers WHERE id = $1`, []any{r.CustomerID}},
			{redactRecovery + ` WHERE $1 <> '' AND lower(recipient) = $1`, []any{email}},
			{`UPDATE purchase_mails SET recipient = '', contact_name = ''
 WHERE ($1 <> '' AND lower(recipient) = $1) OR order_id = ANY($2::bigint[])`, []any{email, pgArray(r.OrderIDs)}},
			{redactCampaignRecipients + ` WHERE customer_id = $1 OR ($2 <> '' AND lower(recipient) = $2)`, []any{r.CustomerID, email}},
		}
		for _, st := range steps {
			if _, err := tx.ExecContext(ctx, st.query, st.args...); err != nil {
				return dbErr(op, err)
			}
		}
		return nil
	})
}

// redactCampaignRecipients borra dirección y nombre de las campañas de mail
// (DECISIONES.md #62); a quien esperaba su mail ya no le sale.
const redactCampaignRecipients = `UPDATE mail_campaign_recipients SET recipient = '', first_name = '',
 status = CASE WHEN status = 'pending' THEN 'skipped' ELSE status END,
 detail = CASE WHEN status = 'pending' THEN 'no salió: la persona pidió borrar sus datos' ELSE '' END`

// RedactStore borra la copia y las direcciones y nombres de todos los mails.
// Los resultados (entregas, aperturas, lecciones) quedan: no tienen datos de
// nadie.
func (s *Store) RedactStore(ctx context.Context) error {
	const op = "postgres.RedactStore"
	return s.withTx(ctx, op, func(tx *sql.Tx) error {
		for _, q := range []string{
			// Choca con el bloqueo de ReplaceCustomers: espera a que termine
			// una copia en curso y recién ahí borra, con lo que copió adentro.
			`LOCK TABLE customer_redactions IN EXCLUSIVE MODE`,
			`DELETE FROM customers`,
			redactRecovery,
			`UPDATE purchase_mails SET recipient = '', contact_name = ''`,
			redactCampaignRecipients,
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return dbErr(op, err)
			}
		}
		return nil
	})
}
