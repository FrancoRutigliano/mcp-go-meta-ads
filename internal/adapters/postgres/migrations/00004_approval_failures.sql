-- Códigos de aprobación incorrectos (DECISIONES.md #36): el bloqueo por
-- intentos sobrevive a un reinicio.

-- +goose Up
CREATE TABLE approval_failures (
  id        BIGSERIAL PRIMARY KEY,
  failed_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX approval_failures_failed_at_idx ON approval_failures (failed_at);

-- +goose Down
DROP TABLE approval_failures;
