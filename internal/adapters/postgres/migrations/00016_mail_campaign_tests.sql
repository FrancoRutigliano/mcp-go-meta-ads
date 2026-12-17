-- Prueba obligatoria del mail de campaña (DECISIONES.md #63): antes de
-- aprobar, cada versión sale a los mails de confianza de Franco. Se guarda la
-- huella del contenido que salió: si el mail cambia, la prueba ya no vale.
-- Las direcciones no se guardan (están en TEST_MAIL_RECIPIENTS). mails
-- cuenta para el tope diario de mails de campaña.

-- +goose Up
CREATE TABLE mail_campaign_tests (
  id          BIGSERIAL PRIMARY KEY,
  campaign_id BIGINT NOT NULL REFERENCES mail_campaigns (id),
  fingerprint TEXT NOT NULL,
  mails       INT NOT NULL CHECK (mails >= 0),
  status      TEXT NOT NULL CHECK (status IN ('sending','sent','failed')),
  detail      TEXT NOT NULL DEFAULT '',
  created_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX mail_campaign_tests_campaign_idx ON mail_campaign_tests (campaign_id, id) WHERE status = 'sent';
CREATE INDEX mail_campaign_tests_created_idx ON mail_campaign_tests (created_at);

-- +goose Down
DROP TABLE IF EXISTS mail_campaign_tests;
