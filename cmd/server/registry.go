package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/postgres"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/config"
)

const migrateTimeout = 30 * time.Second

// buildRegistry abre la base del registro y aplica las migraciones. Sin
// DATABASE_URL el registro queda apagado y se avisa en el log. Si la URL está
// pero la base no responde, no se arranca: un registro roto en silencio haría
// que los frenos fallen sin explicación.
func buildRegistry(cfg *config.Config) (*registryapp.Service, func()) {
	if cfg.DatabaseURL == "" {
		slog.Warn("DATABASE_URL vacía: el registro compartido está apagado y sus herramientas no se publican")
		return nil, func() {}
	}
	db, err := postgres.Open(cfg.DatabaseURL)
	if err != nil {
		slog.Error("no se pudo abrir la base del registro; no se puede arrancar", "error", err)
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), migrateTimeout)
	defer cancel()
	if err := postgres.Migrate(ctx, db); err != nil {
		slog.Error("no se pudo migrar la base del registro; no se puede arrancar", "error", err)
		os.Exit(1)
	}
	// Aprobaciones: falla cerrado hasta que Franco elija el mecanismo (DECISIONES.md #3).
	svc := registryapp.New(postgres.NewStore(db), registryapp.DenyAll{}, cfg.Timezone, time.Now)
	slog.Info("registro compartido listo", "timezone", cfg.Timezone.String(), "approvals", "deny_all")
	return svc, func() {
		if err := db.Close(); err != nil {
			slog.Error("no se pudo cerrar la base del registro", "error", err)
		}
	}
}
