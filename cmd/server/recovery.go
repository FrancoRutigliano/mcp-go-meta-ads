package main

import (
	"log/slog"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/postgres"
	"github.com/mashats/meta-ads-manager/internal/adapters/resend"
	"github.com/mashats/meta-ads-manager/internal/adapters/tiendanube"
	"github.com/mashats/meta-ads-manager/internal/app/recoveryapp"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/config"
)

// buildRecovery arma los mails de recuperación de carritos (DECISIONES.md
// #46). Necesita Resend, Tiendanube y la base; sin alguno, sus herramientas
// no se publican.
func buildRecovery(cfg *config.Config, store *postgres.Store, verifier registryapp.ApprovalVerifier,
	links recoveryapp.UnsubscribeLinks) *recoveryapp.Service {
	switch {
	case !cfg.Recovery.Enabled():
		slog.Warn("mails de recuperación apagados: falta RESEND_API_KEY o RECOVERY_FROM_EMAIL")
		return nil
	case !cfg.Tiendanube.Enabled():
		slog.Warn("mails de recuperación apagados: Tiendanube sin conectar")
		return nil
	}
	checkouts := tiendanube.New(cfg.Tiendanube.AccessToken, cfg.Tiendanube.StoreID,
		tiendanube.WithUserAgent(cfg.Tiendanube.UserAgent))
	svc := recoveryapp.New(recoveryapp.Deps{
		Checkouts: checkouts, Store: store, Mailer: resend.New(cfg.Recovery.ResendAPIKey, cfg.Recovery.FromEmail),
		Verifier: verifier, Links: links,
	}, recoveryapp.Config{DailyCap: cfg.Recovery.DailyCap}, cfg.Timezone, time.Now)
	slog.Info("mails de recuperación listos", "from", cfg.Recovery.FromEmail, "tope_diario", cfg.Recovery.DailyCap)
	return svc
}
