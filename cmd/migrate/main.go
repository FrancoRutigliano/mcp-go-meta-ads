// Comando migrate: aplica las migraciones del registro a la base de
// DATABASE_URL y lista las tablas. El servidor también migra al arrancar; esto
// sirve para preparar la base antes del deploy.
//
//	DATABASE_URL=... go run ./cmd/migrate
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/postgres"
)

const timeout = 60 * time.Second

func main() {
	url := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if url == "" {
		fmt.Fprintln(os.Stderr, "falta DATABASE_URL")
		os.Exit(1)
	}
	db, err := postgres.Open(url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "no se pudo abrir la base:", err)
		os.Exit(1)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := postgres.Migrate(ctx, db); err != nil {
		fmt.Fprintln(os.Stderr, "la migración falló:", err)
		os.Exit(1)
	}
	rows, err := db.QueryContext(ctx, `SELECT table_name FROM information_schema.tables
 WHERE table_schema = 'public' ORDER BY table_name`)
	if err != nil {
		fmt.Fprintln(os.Stderr, "no se pudieron listar las tablas:", err)
		os.Exit(1)
	}
	defer rows.Close()
	fmt.Println("Migración aplicada. Tablas:")
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(" -", name)
	}
}
