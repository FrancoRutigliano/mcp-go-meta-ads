-- Mail post compra (DECISIONES.md #60): una plantilla aprobada por Franco y
-- un mail por pedido pagado. El índice único de order_id es el freno que
-- impide mandar dos veces; el índice parcial deja una sola plantilla activa.

-- +goose Up
CREATE TABLE purchase_mail_templates (
  id          BIGSERIAL PRIMARY KEY,
  subject     TEXT NOT NULL,
  body        TEXT NOT NULL,
  status      TEXT NOT NULL CHECK (status IN ('pending','active','replaced','stopped')),
  created_at  TIMESTAMPTZ NOT NULL,
  approved_by TEXT NOT NULL DEFAULT '',
  approved_at TIMESTAMPTZ,
  stopped_by  TEXT NOT NULL DEFAULT '',
  stopped_at  TIMESTAMPTZ
);
CREATE UNIQUE INDEX purchase_mail_templates_one_active
  ON purchase_mail_templates ((true)) WHERE status = 'active';

CREATE TABLE purchase_mails (
  id           BIGSERIAL PRIMARY KEY,
  order_id     BIGINT NOT NULL UNIQUE,
  order_number BIGINT NOT NULL DEFAULT 0,
  template_id  BIGINT NOT NULL REFERENCES purchase_mail_templates (id),
  recipient    TEXT NOT NULL,
  contact_name TEXT NOT NULL DEFAULT '',
  order_total  NUMERIC(14,2) NOT NULL DEFAULT 0,
  products     JSONB NOT NULL DEFAULT '[]',
  coupon_id    BIGINT NOT NULL DEFAULT 0,
  coupon_code  TEXT NOT NULL DEFAULT '',
  status       TEXT NOT NULL CHECK (status IN ('sending','sent','uncertain','skipped','failed')),
  detail       TEXT NOT NULL DEFAULT '',
  created_at   TIMESTAMPTZ NOT NULL,
  sent_at      TIMESTAMPTZ,
  provider_id  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX purchase_mails_created_at_idx ON purchase_mails (created_at);
CREATE INDEX purchase_mails_provider_id_idx ON purchase_mails (provider_id) WHERE provider_id <> '';

-- +goose Down
DROP TABLE IF EXISTS purchase_mails;
DROP TABLE IF EXISTS purchase_mail_templates;
