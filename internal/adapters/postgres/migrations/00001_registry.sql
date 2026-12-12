-- Registro compartido del sistema de anuncios (docs/ORQUESTACION.md, sección 14, paso 1).

-- +goose Up
CREATE TYPE rec_status AS ENUM ('proposed','approved','rejected','executed','measured','failed');
CREATE TYPE rec_variable AS ENUM ('audience','copy','creative','voice','budget','status');
CREATE TYPE ad_state AS ENUM ('learning','evaluating','winner','adjusting','replace','paused');

CREATE TABLE recommendations (
  id               BIGSERIAL PRIMARY KEY,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  target_type      TEXT NOT NULL CHECK (target_type IN ('campaign','adset','ad')),
  target_id        TEXT NOT NULL,
  type             TEXT NOT NULL,
  variable_changed rec_variable NOT NULL,
  hypothesis       TEXT NOT NULL,
  expected_effect  TEXT NOT NULL,
  baseline_metrics JSONB NOT NULL,
  cost_estimate    NUMERIC(14,2),
  status           rec_status NOT NULL DEFAULT 'proposed',
  approved_by      TEXT,
  approved_at      TIMESTAMPTZ,
  rejected_reason  TEXT,
  fingerprint      TEXT NOT NULL
);
CREATE INDEX recommendations_fingerprint_idx ON recommendations (fingerprint);
CREATE INDEX recommendations_status_idx ON recommendations (status);
CREATE INDEX recommendations_target_id_idx ON recommendations (target_id);

CREATE TABLE executions (
  id                BIGSERIAL PRIMARY KEY,
  recommendation_id BIGINT REFERENCES recommendations(id),
  executed_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  tool              TEXT NOT NULL,
  params            JSONB NOT NULL,
  result            JSONB,
  error             TEXT
);
CREATE INDEX executions_recommendation_id_idx ON executions (recommendation_id);

CREATE TABLE outcomes (
  id                BIGSERIAL PRIMARY KEY,
  recommendation_id BIGINT NOT NULL REFERENCES recommendations(id),
  measured_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  window_days       INT NOT NULL CHECK (window_days >= 3),
  metrics_after     JSONB NOT NULL,
  delta_pct         JSONB NOT NULL,
  verdict           TEXT NOT NULL CHECK (verdict IN ('improved','same','worse')),
  confidence        NUMERIC(3,2) NOT NULL CHECK (confidence BETWEEN 0 AND 1)
);
CREATE INDEX outcomes_recommendation_id_idx ON outcomes (recommendation_id);

CREATE TABLE learnings (
  id              BIGSERIAL PRIMARY KEY,
  variable        rec_variable NOT NULL,
  statement       TEXT NOT NULL,
  evidence_ids    BIGINT[] NOT NULL,
  effect_pct_avg  NUMERIC(8,2),
  n_tests         INT NOT NULL DEFAULT 1,
  confidence      NUMERIC(3,2) NOT NULL CHECK (confidence BETWEEN 0 AND 1),
  contradictions  INT NOT NULL DEFAULT 0,
  status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','discarded')),
  last_updated    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE ad_states (
  ad_id             TEXT PRIMARY KEY,
  state             ad_state NOT NULL,
  since             TIMESTAMPTZ NOT NULL DEFAULT now(),
  reason            TEXT NOT NULL,
  spend_since_state NUMERIC(14,2) NOT NULL DEFAULT 0
);

CREATE TABLE ad_state_history (
  id         BIGSERIAL PRIMARY KEY,
  ad_id      TEXT NOT NULL,
  from_state ad_state,
  to_state   ad_state NOT NULL,
  reason     TEXT NOT NULL,
  changed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ad_state_history_ad_id_idx ON ad_state_history (ad_id);

CREATE TABLE video_jobs (
  job_id            TEXT PRIMARY KEY,
  recommendation_id BIGINT NOT NULL REFERENCES recommendations(id),
  status            TEXT NOT NULL,
  video_url         TEXT,
  audio_url         TEXT,
  final_url         TEXT,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE spend_guard (
  date            DATE PRIMARY KEY,
  spent_today     NUMERIC(14,2) NOT NULL DEFAULT 0,
  daily_cap       NUMERIC(14,2) NOT NULL,
  brake_triggered BOOLEAN NOT NULL DEFAULT false,
  brake_reason    TEXT
);

-- +goose Down
DROP TABLE spend_guard;
DROP TABLE video_jobs;
DROP TABLE ad_state_history;
DROP TABLE ad_states;
DROP TABLE learnings;
DROP TABLE outcomes;
DROP TABLE executions;
DROP TABLE recommendations;
DROP TYPE ad_state;
DROP TYPE rec_variable;
DROP TYPE rec_status;
