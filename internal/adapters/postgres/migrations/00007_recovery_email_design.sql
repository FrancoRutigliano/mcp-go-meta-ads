-- El mail de recuperación con diseño muestra subtotal y envío, y cada
-- producto con foto y variante (DECISIONES.md #47). products pasa a guardar
-- objetos; las filas viejas con nombres sueltos se siguen leyendo.

-- +goose Up
ALTER TABLE recovery_emails
  ADD COLUMN checkout_subtotal NUMERIC(14,2) NOT NULL DEFAULT 0,
  ADD COLUMN checkout_shipping NUMERIC(14,2) NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE recovery_emails
  DROP COLUMN checkout_subtotal,
  DROP COLUMN checkout_shipping;
