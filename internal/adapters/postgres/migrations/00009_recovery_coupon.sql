-- El mail de recuperación puede llevar un cupón único de un solo uso que se
-- crea en Tiendanube al aprobar (DECISIONES.md #55). coupon_id pasa a ser el
-- id del cupón creado; coupon_code, su código.

-- +goose Up
ALTER TABLE recovery_emails
  ADD COLUMN coupon_percent SMALLINT NOT NULL DEFAULT 0 CHECK (coupon_percent IN (0, 10)),
  ADD COLUMN coupon_code TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE recovery_emails
  DROP COLUMN coupon_percent,
  DROP COLUMN coupon_code;
