-- Las recomendaciones de crear públicos actúan sobre la cuenta, no sobre una
-- campaña, conjunto o anuncio (DECISIONES.md #38). Se busca la restricción que
-- es sólo de la columna target_type, sin depender del nombre que le puso
-- Postgres ni tocar otras que la mencionen. El Down falla si ya hay
-- recomendaciones con target_type 'account': hay que decidir qué hacer con ellas.

-- +goose Up
-- +goose StatementBegin
DO $$
DECLARE c text;
BEGIN
  FOR c IN SELECT con.conname
           FROM pg_constraint con
           JOIN pg_attribute att ON att.attrelid = con.conrelid AND att.attnum = con.conkey[1]
           WHERE con.conrelid = 'recommendations'::regclass AND con.contype = 'c'
             AND array_length(con.conkey, 1) = 1 AND att.attname = 'target_type'
  LOOP
    EXECUTE format('ALTER TABLE recommendations DROP CONSTRAINT %I', c);
  END LOOP;
END $$;
-- +goose StatementEnd
ALTER TABLE recommendations ADD CONSTRAINT recommendations_target_type_check
  CHECK (target_type IN ('campaign','adset','ad','account'));

-- +goose Down
ALTER TABLE recommendations DROP CONSTRAINT recommendations_target_type_check;
ALTER TABLE recommendations ADD CONSTRAINT recommendations_target_type_check
  CHECK (target_type IN ('campaign','adset','ad'));
