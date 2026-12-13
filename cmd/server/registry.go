package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/postgres"
	"github.com/mashats/meta-ads-manager/internal/adapters/totp"
	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/app/brake"
	"github.com/mashats/meta-ads-manager/internal/app/guards"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/config"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

const (
	migrateTimeout = 30 * time.Second
	brakeInterval  = time.Hour
)

// buildRegistry abre la base del registro y aplica las migraciones. Sin
// DATABASE_URL el registro queda apagado y se avisa en el log. Si la URL está
// pero la base no responde, no se arranca: un registro roto en silencio haría
// que los frenos fallen sin explicación.
func buildRegistry(cfg *config.Config, stock ports.StockChecker) (*registryapp.Service, app.ExecutionGate, brake.Store, func()) {
	if cfg.DatabaseURL == "" {
		slog.Warn("DATABASE_URL vacía: el registro compartido está apagado y sus herramientas no se publican")
		return nil, nil, nil, func() {}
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
	store := postgres.NewStore(db)
	verifier, mode := approvalVerifier(cfg, store)
	svc := registryapp.New(store, verifier, cfg.Timezone, time.Now)
	gate := guards.New(guards.Deps{Recs: store, Spend: store, Claimer: store, Stock: stock, Log: store},
		cfg.Timezone, time.Now)
	slog.Info("registro compartido listo", "timezone", cfg.Timezone.String(), "approvals", mode)
	return svc, gate, store, func() {
		if err := db.Close(); err != nil {
			slog.Error("no se pudo cerrar la base del registro", "error", err)
		}
	}
}

// approvalVerifier elige cómo se verifican las aprobaciones. Sin clave, se
// rechaza todo (DECISIONES.md #3). Con una clave inválida no se arranca: sería
// un freno roto que nadie ve.
func approvalVerifier(cfg *config.Config, steps totp.StepStore) (registryapp.ApprovalVerifier, string) {
	if cfg.ApprovalTOTPSecret == "" {
		slog.Warn("APPROVAL_TOTP_SECRET vacía: toda aprobación se rechaza; generala con go run ./cmd/totp-setup")
		return registryapp.DenyAll{}, "deny_all"
	}
	v, err := totp.New(cfg.ApprovalTOTPSecret, steps, time.Now)
	if err != nil {
		slog.Error("APPROVAL_TOTP_SECRET inválida; no se puede arrancar", "error", err)
		os.Exit(1)
	}
	return v, "totp"
}

// stockUnavailable falla cerrado cuando Tiendanube no está conectado: ningún
// cambio que dependa de stock pasa sin poder verificarlo.
type stockUnavailable struct{}

func (stockUnavailable) InStock(context.Context, string) (bool, error) {
	return false, errors.New("Tiendanube todavía no está conectado: no se puede verificar el stock")
}
