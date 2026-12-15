-- Creativos en el bucket privado de Railway (DECISIONES.md #48).
-- video_jobs guarda claves del bucket, no URL públicas: las URL se firman al
-- leer. creative_ads dice qué anuncio usa cada archivo, para no borrar uno
-- que esté activo. creative_deletions son los borrados que aprueba Franco.

-- +goose Up
ALTER TABLE video_jobs RENAME COLUMN video_url TO video_key;
ALTER TABLE video_jobs RENAME COLUMN audio_url TO audio_key;
ALTER TABLE video_jobs RENAME COLUMN final_url TO final_key;
ALTER TABLE video_jobs
  ADD COLUMN audio_mode TEXT NOT NULL DEFAULT 'music' CHECK (audio_mode IN ('music','voice')),
  ADD COLUMN prompt     TEXT NOT NULL DEFAULT '',
  ADD COLUMN product_id BIGINT;

CREATE TABLE creative_ads (
  key        TEXT NOT NULL,
  ad_id      TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (key, ad_id)
);

CREATE TABLE creative_deletions (
  id          BIGSERIAL PRIMARY KEY,
  key         TEXT NOT NULL,
  size_bytes  BIGINT NOT NULL DEFAULT 0,
  reason      TEXT NOT NULL,
  status      TEXT NOT NULL CHECK (status IN ('pending','deleted','failed','expired')),
  detail      TEXT NOT NULL DEFAULT '',
  proposed_at TIMESTAMPTZ NOT NULL,
  approved_by TEXT NOT NULL DEFAULT '',
  approved_at TIMESTAMPTZ,
  deleted_at  TIMESTAMPTZ
);
CREATE UNIQUE INDEX creative_deletions_one_pending
  ON creative_deletions (key) WHERE status = 'pending';

-- +goose Down
DROP TABLE creative_deletions;
DROP TABLE creative_ads;
ALTER TABLE video_jobs DROP COLUMN product_id, DROP COLUMN prompt, DROP COLUMN audio_mode;
ALTER TABLE video_jobs RENAME COLUMN final_key TO final_url;
ALTER TABLE video_jobs RENAME COLUMN audio_key TO audio_url;
ALTER TABLE video_jobs RENAME COLUMN video_key TO video_url;
