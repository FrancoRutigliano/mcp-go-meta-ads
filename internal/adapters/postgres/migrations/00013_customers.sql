-- Copia diaria de los clientes de Tiendanube (DECISIONES.md #61): lo justo
-- para armar grupos y mandarles mails. Ni dirección, ni teléfono, ni
-- documento. customer_redactions guarda sólo el id de quien pidió que se
-- borren sus datos, para no volver a copiarlo.

-- +goose Up
CREATE TABLE customers (
  id                BIGINT PRIMARY KEY CHECK (id > 0),
  name              TEXT NOT NULL DEFAULT '',
  email             TEXT NOT NULL DEFAULT '',
  accepts_marketing BOOLEAN NOT NULL DEFAULT false,
  paid_orders       INTEGER NOT NULL DEFAULT 0 CHECK (paid_orders >= 0),
  spent             NUMERIC(14,2) NOT NULL DEFAULT 0 CHECK (spent >= 0),
  first_paid_at     TIMESTAMPTZ,
  last_paid_at      TIMESTAMPTZ,
  created_at        TIMESTAMPTZ,
  synced_at         TIMESTAMPTZ NOT NULL
);
CREATE INDEX customers_last_paid_at_idx ON customers (last_paid_at);

CREATE TABLE customer_redactions (
  customer_id BIGINT PRIMARY KEY,
  redacted_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE customer_syncs (
  id          BIGSERIAL PRIMARY KEY,
  started_at  TIMESTAMPTZ NOT NULL,
  finished_at TIMESTAMPTZ NOT NULL,
  ok          BOOLEAN NOT NULL,
  customers   INTEGER NOT NULL DEFAULT 0,
  paid_orders INTEGER NOT NULL DEFAULT 0,
  detail      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX customer_syncs_ok_idx ON customer_syncs (finished_at) WHERE ok;

-- +goose Down
DROP TABLE IF EXISTS customer_syncs;
DROP TABLE IF EXISTS customer_redactions;
DROP TABLE IF EXISTS customers;
