-- Valor exacto que cambia cada recomendación (DECISIONES.md #34), para que
-- Franco lo vea en la página de aprobación. Las anteriores quedan en NULL.

-- +goose Up
ALTER TABLE recommendations ADD COLUMN main_value TEXT;

-- +goose Down
ALTER TABLE recommendations DROP COLUMN main_value;
