-- Lecciones de los mails (DECISIONES.md #59): qué asunto, oferta, segmento,
-- imagen, texto u horario funciona, con los mails de recuperación que la
-- respaldan. Igual que learnings, dos contradicciones la descartan.

-- +goose Up
CREATE TABLE mail_learnings (
  id                 BIGSERIAL PRIMARY KEY,
  variable           TEXT NOT NULL CHECK (variable IN ('subject','offer','segment','image','body','timing')),
  metric             TEXT NOT NULL CHECK (metric IN ('open_rate','click_rate','sales')),
  statement          TEXT NOT NULL,
  evidence_email_ids BIGINT[] NOT NULL,
  effect_pct_avg     NUMERIC(8,2) NOT NULL DEFAULT 0,
  n_tests            INT NOT NULL DEFAULT 1,
  confidence         NUMERIC(3,2) NOT NULL CHECK (confidence BETWEEN 0 AND 1),
  contradictions     INT NOT NULL DEFAULT 0,
  status             TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','discarded')),
  last_updated       TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS mail_learnings;
