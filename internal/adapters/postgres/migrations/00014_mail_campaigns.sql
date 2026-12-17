-- Mail de campaña a un grupo de clientes (DECISIONES.md #62). Cada campaña
-- guarda sus versiones (A y B) y su calendario; el grupo se congela al
-- aprobar en mail_campaign_recipients, con la mitad que le tocó a cada uno.
-- El índice único (campaign_id, customer_id) impide mandarle dos veces a la
-- misma persona en una campaña.

-- +goose Up
CREATE TABLE mail_campaigns (
  id                BIGSERIAL PRIMARY KEY,
  name              TEXT NOT NULL,
  variable          TEXT NOT NULL CHECK (variable IN ('','asunto','contenido','oferta','horario')),
  versions          JSONB NOT NULL,
  segment           JSONB NOT NULL,
  start_date        DATE NOT NULL,
  skip_dates        JSONB NOT NULL DEFAULT '[]',
  daily_limit       INT NOT NULL CHECK (daily_limit > 0),
  button_text       TEXT NOT NULL,
  button_url        TEXT NOT NULL,
  coupon_valid_days INT NOT NULL DEFAULT 0 CHECK (coupon_valid_days >= 0),
  coupon_end        DATE,
  status            TEXT NOT NULL CHECK (status IN ('pending','sending','done','stopped')),
  detail            TEXT NOT NULL DEFAULT '',
  created_at        TIMESTAMPTZ NOT NULL,
  approved_by       TEXT NOT NULL DEFAULT '',
  approved_at       TIMESTAMPTZ,
  stopped_by        TEXT NOT NULL DEFAULT '',
  stopped_at        TIMESTAMPTZ,
  recipients        INT NOT NULL DEFAULT 0
);
CREATE INDEX mail_campaigns_sending_idx ON mail_campaigns (id) WHERE status = 'sending';

CREATE TABLE mail_campaign_recipients (
  id          BIGSERIAL PRIMARY KEY,
  campaign_id BIGINT NOT NULL REFERENCES mail_campaigns (id),
  customer_id BIGINT NOT NULL,
  recipient   TEXT NOT NULL,
  first_name  TEXT NOT NULL DEFAULT '',
  version     TEXT NOT NULL CHECK (version IN ('A','B')),
  status      TEXT NOT NULL CHECK (status IN ('pending','sending','sent','uncertain','skipped','failed')),
  detail      TEXT NOT NULL DEFAULT '',
  claimed_at  TIMESTAMPTZ,
  sent_at     TIMESTAMPTZ,
  provider_id TEXT NOT NULL DEFAULT '',
  UNIQUE (campaign_id, customer_id)
);
CREATE INDEX mail_campaign_recipients_queue_idx ON mail_campaign_recipients (campaign_id, version, id) WHERE status = 'pending';
CREATE INDEX mail_campaign_recipients_claimed_idx ON mail_campaign_recipients (claimed_at);
CREATE INDEX mail_campaign_recipients_provider_idx ON mail_campaign_recipients (provider_id) WHERE provider_id <> '';
CREATE INDEX mail_campaign_recipients_customer_idx ON mail_campaign_recipients (customer_id);

-- +goose Down
DROP TABLE IF EXISTS mail_campaign_recipients;
DROP TABLE IF EXISTS mail_campaigns;
