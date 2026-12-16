-- Resultados de los mails que avisa Resend por webhook (DECISIONES.md #58):
-- entregas, aperturas, clics, rebotes y quejas. event_id es el id del aviso;
-- Resend reintenta con el mismo y se guarda una sola vez. No se guarda la
-- dirección: se cruza con recovery_emails por provider_id.

-- +goose Up
CREATE TABLE mail_events (
  event_id    TEXT PRIMARY KEY,
  email_id    TEXT NOT NULL,
  kind        TEXT NOT NULL CHECK (kind IN ('sent','delivered','delivery_delayed','bounced','complained','opened','clicked','failed','suppressed')),
  occurred_at TIMESTAMPTZ NOT NULL,
  link        TEXT NOT NULL DEFAULT '',
  bounce_type TEXT NOT NULL DEFAULT '',
  detail      TEXT NOT NULL DEFAULT '',
  received_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX mail_events_email_id_idx ON mail_events (email_id);
CREATE INDEX recovery_emails_provider_id_idx ON recovery_emails (provider_id) WHERE provider_id <> '';

-- +goose Down
DROP INDEX IF EXISTS recovery_emails_provider_id_idx;
DROP TABLE IF EXISTS mail_events;
