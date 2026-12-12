package postgres

import (
	"fmt"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// numeric convierte centavos al texto que acepta NUMERIC(14,2).
func numeric(m domain.Money) string {
	sign := ""
	c := m.Cents
	if c < 0 {
		sign, c = "-", -c
	}
	return fmt.Sprintf("%s%d.%02d", sign, c/100, c%100)
}

// Las lecturas convierten con (col * 100)::bigint para traer centavos enteros.
