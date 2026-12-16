package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/postgres"
	"github.com/mashats/meta-ads-manager/internal/adapters/resend"
	"github.com/mashats/meta-ads-manager/internal/adapters/tiendanube"
	"github.com/mashats/meta-ads-manager/internal/app/recoveryapp"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/config"
)

// logoTimeout acota la lectura del logo al arrancar.
const logoTimeout = 10 * time.Second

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
	logo := storeLogo(checkouts)
	svc := recoveryapp.New(recoveryapp.Deps{
		Checkouts: checkouts, Coupons: checkouts, Store: store, Mailer: resend.New(cfg.Recovery.ResendAPIKey, cfg.Recovery.FromEmail),
		Verifier: verifier, Links: links,
	}, recoveryapp.Config{DailyCap: cfg.Recovery.DailyCap, LogoURL: logo}, cfg.Timezone, time.Now)
	slog.Info("mails de recuperación listos", "from", cfg.Recovery.FromEmail, "tope_diario", cfg.Recovery.DailyCap,
		"con_logo", logo != "")
	return svc
}

// storeLogo lee el logo de la tienda para el encabezado del mail. Si
// Tiendanube no responde, el mail sale con el nombre de la tienda.
func storeLogo(c *tiendanube.Client) string {
	ctx, cancel := context.WithTimeout(context.Background(), logoTimeout)
	defer cancel()
	logo, err := c.StoreLogo(ctx)
	if err != nil {
		slog.Warn("no se pudo leer el logo de la tienda: los mails salen con el nombre", "error", err)
		return ""
	}
	return logo
}
