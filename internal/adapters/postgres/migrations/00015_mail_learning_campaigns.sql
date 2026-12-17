-- Las lecciones de mails también se apoyan en campañas A/B (DECISIONES.md #62).

-- +goose Up
ALTER TABLE mail_learnings ADD COLUMN evidence_campaign_ids BIGINT[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE mail_learnings DROP COLUMN IF EXISTS evidence_campaign_ids;
