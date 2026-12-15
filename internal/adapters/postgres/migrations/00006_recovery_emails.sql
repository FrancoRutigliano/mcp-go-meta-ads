-- Mails de recuperación de carritos abandonados y bajas (DECISIONES.md #46).
-- Un solo mail por carrito: el índice único parcial impide otro mientras
-- haya uno pendiente, en curso, enviado, dudoso u omitido.

-- +goose Up
CREATE TABLE recovery_emails (
  id             BIGSERIAL PRIMARY KEY,
  checkout_id    BIGINT NOT NULL,
  recipient      TEXT NOT NULL,
  contact_name   TEXT NOT NULL DEFAULT '',
  subject        TEXT NOT NULL,
  body           TEXT NOT NULL,
  coupon_id      BIGINT NOT NULL DEFAULT 0,
  checkout_url   TEXT NOT NULL,
  checkout_total NUMERIC(14,2) NOT NULL DEFAULT 0,
  products       JSONB NOT NULL DEFAULT '[]',
  status         TEXT NOT NULL CHECK (status IN ('pending','sending','sent','uncertain','skipped','failed','expired')),
  created_at     TIMESTAMPTZ NOT NULL,
  approved_by    TEXT NOT NULL DEFAULT '',
  approved_at    TIMESTAMPTZ,
  attempted_at   TIMESTAMPTZ,
  sent_at        TIMESTAMPTZ,
  provider_id    TEXT NOT NULL DEFAULT '',
  detail         TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX recovery_emails_one_per_checkout
  ON recovery_emails (checkout_id)
  WHERE status IN ('pending','sending','sent','uncertain','skipped');
CREATE INDEX recovery_emails_attempted_at_idx ON recovery_emails (attempted_at);

CREATE TABLE email_unsubscribes (
  address         TEXT PRIMARY KEY,
  unsubscribed_at TIMESTAMPTZ NOT NULL
);

-- +goose Down
DROP TABLE email_unsubscribes;
DROP TABLE recovery_emails;
