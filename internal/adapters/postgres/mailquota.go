package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
)

// mailQuotaLock serializa entre servidores (durante un deploy andan dos un
// rato) todo pedido de lugar de cualquier tipo de mail: el cupo se cuenta y
// el mail se toma en la misma transacción, así nunca se pasa. Se toma
// siempre último (después de campaignSendLock), así no hay bloqueos cruzados.
const mailQuotaLock = 620065

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

const mailQuotaColumns = `plan_monthly, plan_daily, daily_total, limits, set_by, set_at`

// MailQuotaSettings lee la configuración que vale (la última); false si
// todavía no hay ninguna.
func (s *Store) MailQuotaSettings(ctx context.Context) (mailquota.Settings, bool, error) {
	return latestMailQuota(ctx, s.db, "postgres.MailQuotaSettings")
}

// SaveMailQuotaSettings guarda una configuración nueva, que pasa a valer.
func (s *Store) SaveMailQuotaSettings(ctx context.Context, st mailquota.Settings) (mailquota.Settings, error) {
	const op = "postgres.SaveMailQuotaSettings"
	limits, err := json.Marshal(st.Limits)
	if err != nil {
		return mailquota.Settings{}, dbErr(op, err)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO mail_quota_settings (`+mailQuotaColumns+`) VALUES ($1, $2, $3, $4, $5, $6)`,
		st.PlanMonthly, st.PlanDaily, st.DailyTotal, limits, st.SetBy, st.SetAt)
	if err != nil {
		return mailquota.Settings{}, dbErr(op, err)
	}
	return st, nil
}

// SeedMailQuotaSettings guarda st sólo si nunca hubo configuración, y
// devuelve la que vale. Dos servidores que arrancan juntos guardan una sola.
func (s *Store) SeedMailQuotaSettings(ctx context.Context, st mailquota.Settings) (mailquota.Settings, error) {
	const op = "postgres.SeedMailQuotaSettings"
	limits, err := json.Marshal(st.Limits)
	if err != nil {
		return mailquota.Settings{}, dbErr(op, err)
	}
	var out mailquota.Settings
	err = s.withTx(ctx, op, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, mailQuotaLock); err != nil {
			return dbErr(op, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO mail_quota_settings (`+mailQuotaColumns+`)
 SELECT $1, $2, $3, $4, $5, $6 WHERE NOT EXISTS (SELECT 1 FROM mail_quota_settings)`,
			st.PlanMonthly, st.PlanDaily, st.DailyTotal, limits, st.SetBy, st.SetAt); err != nil {
			return dbErr(op, err)
		}
		got, _, err := latestMailQuota(ctx, tx, op)
		out = got
		return err
	})
	return out, err
}

// MailQuotaUsage cuenta los mails de cada tipo del día y, entre todos, del mes.
func (s *Store) MailQuotaUsage(ctx context.Context, w mailquota.Window) (mailquota.Usage, error) {
	return mailQuotaUsage(ctx, s.db, "postgres.MailQuotaUsage", w)
}

// admitMail revisa, dentro de la transacción tx, que haya lugar para el
// pedido g. Devuelve mailquota.ErrNoRoom si no lo hay: el que llama no
// tiene que tomar el mail. El bloqueo dura hasta el fin de tx, así lo que
// tome cuenta para el próximo.
func admitMail(ctx context.Context, tx *sql.Tx, op string, g mailquota.Gate) error {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, mailQuotaLock); err != nil {
		return dbErr(op, err)
	}
	st, found, err := latestMailQuota(ctx, tx, op)
	if err != nil {
		return err
	}
	if !found {
		return dbErr(op, errors.New("los cupos de mails no están configurados (el servidor los arma al arrancar)"))
	}
	w := g.Window
	if st.PlanMonthly == 0 {
		w.Month = w.Day // sin tope por mes no hace falta recorrer el mes entero
	}
	u, err := mailQuotaUsage(ctx, tx, op, w)
	if err != nil {
		return err
	}
	if !st.Allows(u, g.Kind, g.Mails) {
		return fmt.Errorf("%w: %s pidió %d y hay %d", mailquota.ErrNoRoom, g.Kind, g.Mails, st.Free(u, g.Kind))
	}
	return nil
}

func latestMailQuota(ctx context.Context, q rowQuerier, op string) (mailquota.Settings, bool, error) {
	var (
		st     mailquota.Settings
		limits []byte
		setAt  time.Time
	)
	err := q.QueryRowContext(ctx, `SELECT `+mailQuotaColumns+` FROM mail_quota_settings ORDER BY id DESC LIMIT 1`).
		Scan(&st.PlanMonthly, &st.PlanDaily, &st.DailyTotal, &limits, &st.SetBy, &setAt)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return mailquota.Settings{}, false, nil
	case err != nil:
		return mailquota.Settings{}, false, dbErr(op, err)
	}
	if err := json.Unmarshal(limits, &st.Limits); err != nil {
		return mailquota.Settings{}, false, dbErr(op, fmt.Errorf("leer los cupos guardados: %w", err))
	}
	st.SetAt = setAt
	return st, true, nil
}

func mailQuotaUsage(ctx context.Context, q rowQuerier, op string, w mailquota.Window) (mailquota.Usage, error) {
	rows, err := q.QueryContext(ctx, `SELECT kind, COALESCE(sum(mails) FILTER (WHERE at >= $1), 0), sum(mails)
 FROM mail_quota_attempts WHERE at >= LEAST($1::timestamptz, $2::timestamptz) GROUP BY kind`, w.Day, w.Month)
	if err != nil {
		return mailquota.Usage{}, dbErr(op, err)
	}
	defer rows.Close()
	u := mailquota.Usage{Day: map[mailquota.Kind]int{}}
	for rows.Next() {
		var (
			kind       string
			day, month int
		)
		if err := rows.Scan(&kind, &day, &month); err != nil {
			return mailquota.Usage{}, dbErr(op, err)
		}
		u.Day[mailquota.Kind(kind)] = day
		u.Month += month
	}
	if err := rows.Err(); err != nil {
		return mailquota.Usage{}, dbErr(op, err)
	}
	return u, nil
}
