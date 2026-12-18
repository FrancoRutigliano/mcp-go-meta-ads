-- Cupos de mails por tipo (DECISIONES.md #65). Cada cambio es una fila
-- nueva: vale la última, y las anteriores quedan como historia de quién
-- cambió qué. La vista junta los mails que salieron o pudieron salir de
-- cada tipo, con el mismo criterio que usaba cada tope antes, para contar
-- el cupo de todos en una sola consulta.

-- +goose Up
CREATE TABLE mail_quota_settings (
  id           BIGSERIAL PRIMARY KEY,
  plan_monthly INT NOT NULL CHECK (plan_monthly >= 0),
  plan_daily   INT NOT NULL CHECK (plan_daily >= 0),
  daily_total  INT NOT NULL CHECK (daily_total > 0),
  limits       JSONB NOT NULL,
  set_by       TEXT NOT NULL,
  set_at       TIMESTAMPTZ NOT NULL
);

CREATE VIEW mail_quota_attempts AS
  SELECT 'carrito'::text AS kind, attempted_at AS at, 1 AS mails FROM recovery_emails
   WHERE status IN ('sending','sent','uncertain') AND attempted_at IS NOT NULL
  UNION ALL
  SELECT 'post_compra', created_at, 1 FROM purchase_mails
   WHERE status IN ('sending','sent','uncertain')
  UNION ALL
  SELECT 'campana', claimed_at, 1 FROM mail_campaign_recipients
   WHERE status IN ('sending','sent','uncertain','failed') AND claimed_at IS NOT NULL
  UNION ALL
  SELECT 'prueba', created_at, mails FROM mail_campaign_tests
   WHERE status IN ('sending','sent','failed');

-- +goose Down
DROP VIEW IF EXISTS mail_quota_attempts;
DROP TABLE IF EXISTS mail_quota_settings;
