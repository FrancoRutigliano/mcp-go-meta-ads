-- De quién es el presupuesto que reservó cada activación (DECISIONES.md #66).
-- Lo reservado en un día para un conjunto o campaña es el monto más alto de
-- sus filas: activar otra cosa adentro no lo vuelve a sumar a spent_today.

-- +goose Up
CREATE TABLE spend_holds (
  recommendation_id BIGINT NOT NULL REFERENCES recommendations(id),
  date              DATE NOT NULL,
  holder_id         TEXT NOT NULL,
  amount            NUMERIC(14,2) NOT NULL CHECK (amount >= 0),
  PRIMARY KEY (recommendation_id, holder_id)
);
CREATE INDEX spend_holds_date_holder_idx ON spend_holds (date, holder_id);

-- +goose Down
DROP TABLE IF EXISTS spend_holds;
