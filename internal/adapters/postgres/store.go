package postgres

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// Store implementa los puertos del registro sobre una base Postgres.
type Store struct {
	db *sql.DB
}

// NewStore construye el store sobre un pool ya abierto y migrado.
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// notFound traduce sql.ErrNoRows al error semántico del dominio.
func notFound(op string, err error, what string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NewError(domain.KindNotFound, op, fmt.Errorf("no existe %s", what))
	}
	return domain.NewError(domain.KindUpstream, op, err)
}

func dbErr(op string, err error) error {
	return domain.NewError(domain.KindUpstream, op, err)
}
