-- Último código de aprobación usado (DECISIONES.md #24): una sola fila.

-- +goose Up
CREATE TABLE approval_totp (
  id        SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
  last_step BIGINT NOT NULL
);

-- +goose Down
DROP TABLE approval_totp;
