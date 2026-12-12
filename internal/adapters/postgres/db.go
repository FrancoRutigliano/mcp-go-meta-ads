// Package postgres implementa el registro compartido sobre Postgres
// (docs/ORQUESTACION.md, secciones 5.5 y 6). Todas las consultas son fijas y
// parametrizadas: ninguna herramienta ejecuta SQL libre.
package postgres

import (
	"database/sql"
	"fmt"
	"time"

	// Registra el driver "pgx" para database/sql.
	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	maxOpenConns    = 5
	connMaxLifetime = 30 * time.Minute
)

// Open abre el pool de conexiones. No verifica la conexión: eso lo hace Migrate
// al arrancar.
func Open(url string) (*sql.DB, error) {
	if url == "" {
		return nil, fmt.Errorf("postgres: falta la URL de la base")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		return nil, fmt.Errorf("postgres: abrir: %w", err)
	}
	db.SetMaxOpenConns(maxOpenConns)
	db.SetConnMaxLifetime(connMaxLifetime)
	return db, nil
}
