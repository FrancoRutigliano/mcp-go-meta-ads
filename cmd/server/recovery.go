package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/postgres"
	"github.com/mashats/meta-ads-manager/internal/adapters/resend"
	"github.com/mashats/meta-ads-manager/internal/adapters/tiendanube"
	"github.com/mashats/meta-ads-manager/internal/app/campaignapp"
	"github.com/mashats/meta-ads-manager/internal/app/mailresults"
	"github.com/mashats/meta-ads-manager/internal/app/purchasemailapp"
	"github.com/mashats/meta-ads-manager/internal/app/recoveryapp"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/config"
)

// logoTimeout acota la lectura del logo al arrancar.
const logoTimeout = 10 * time.Second

// mailKit son las piezas que comparten los mails de la tienda.
type mailKit struct {
	shop   *tiendanube.Client
	mailer *resend.Mailer
	logo   string
}

// mailLinks son los links firmados que usan los mails.
type mailLinks interface {
	recoveryapp.UnsubscribeLinks
	purchasemailapp.Links
	campaignapp.Links
}

// mailServices son los tres mails de la tienda.
type mailServices struct {
	recovery  *recoveryapp.Service
	purchase  *purchasemailapp.Service
	campaigns *campaignapp.Service
}

// buildRecovery arma los mails de recuperación de carritos (DECISIONES.md
// #46), el mail post compra (#60) y el de campaña (#62). Necesitan Resend,
// Tiendanube y la base; sin alguno, sus herramientas no se publican.
func buildRecovery(cfg *config.Config, store *postgres.Store, verifier registryapp.ApprovalVerifier,
	links mailLinks, images campaignapp.Images) (mailServices, bool) {
	switch {
	case !cfg.Recovery.Enabled():
		slog.Warn("mails de recuperación, post compra y campaña apagados: falta RESEND_API_KEY o RECOVERY_FROM_EMAIL")
		return mailServices{}, false
	case !cfg.Tiendanube.Enabled():
		slog.Warn("mails de recuperación, post compra y campaña apagados: Tiendanube sin conectar")
		return mailServices{}, false
	}
	shop := tiendanube.New(cfg.Tiendanube.AccessToken, cfg.Tiendanube.StoreID, tiendanube.WithUserAgent(cfg.Tiendanube.UserAgent))
	kit := mailKit{shop: shop, mailer: resend.New(cfg.Recovery.ResendAPIKey, cfg.Recovery.FromEmail), logo: storeLogo(shop)}
	svc := recoveryapp.New(recoveryapp.Deps{
		Checkouts: kit.shop, Coupons: kit.shop, Store: store, Mailer: kit.mailer, Verifier: verifier, Links: links,
	}, recoveryapp.Config{DailyCap: cfg.Recovery.DailyCap, LogoURL: kit.logo}, cfg.Timezone, time.Now)
	slog.Info("mails de recuperación listos", "from", cfg.Recovery.FromEmail, "tope_diario", cfg.Recovery.DailyCap,
		"con_logo", kit.logo != "")
	return mailServices{recovery: svc, purchase: buildPurchaseMail(cfg, store, verifier, links, kit),
		campaigns: buildCampaigns(cfg, store, verifier, links, kit, images)}, true
}

// buildCampaigns arma el mail de campaña A/B (DECISIONES.md #62). No sale
// nada hasta que Franco apruebe una campaña. Sin bucket (images nil), el mail
// no puede llevar imagen principal (DECISIONES.md #64).
func buildCampaigns(cfg *config.Config, store *postgres.Store, verifier registryapp.ApprovalVerifier,
	links campaignapp.Links, kit mailKit, images campaignapp.Images) *campaignapp.Service {
	svc := campaignapp.New(campaignapp.Deps{
		Store: store, Products: kit.shop, Coupons: kit.shop, Orders: kit.shop, Unsubs: store, Mailer: kit.mailer,
		Verifier: verifier, Links: links, Images: images,
	}, campaignapp.Config{DailyCap: cfg.Recovery.CampaignDailyCap, LogoURL: kit.logo, Pace: campaignapp.DefaultPace,
		TestRecipients: cfg.Recovery.TestRecipients}, cfg.Timezone, time.Now)
	slog.Info("mail de campaña listo (sale sólo con una campaña aprobada)", "tope_diario", cfg.Recovery.CampaignDailyCap,
		"mails_de_prueba", len(cfg.Recovery.TestRecipients), "con_imagen", images != nil)
	if len(cfg.Recovery.TestRecipients) == 0 {
		slog.Warn("mail de campaña: falta TEST_MAIL_RECIPIENTS; ninguna campaña se puede aprobar sin la prueba")
	}
	return svc
}

// buildPurchaseMail arma el mail post compra (DECISIONES.md #60). Queda
// apagado hasta que Franco apruebe una plantilla.
func buildPurchaseMail(cfg *config.Config, store *postgres.Store, verifier registryapp.ApprovalVerifier,
	links purchasemailapp.Links, kit mailKit) *purchasemailapp.Service {
	svc := purchasemailapp.New(purchasemailapp.Deps{
		Orders: kit.shop, Coupons: kit.shop, Store: store, Unsubs: store, Mailer: kit.mailer, Verifier: verifier, Links: links,
	}, purchasemailapp.Config{DailyCap: cfg.Recovery.PurchaseDailyCap, LogoURL: kit.logo}, cfg.Timezone, time.Now)
	slog.Info("mail post compra listo (sale sólo con una plantilla aprobada)", "tope_diario", cfg.Recovery.PurchaseDailyCap)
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

// buildMailResults arma los resultados de los mails que avisa Resend
// (DECISIONES.md #58): la tool de lectura va con los mails de recuperación, y
// la dirección que recibe los avisos sólo si está RESEND_WEBHOOK_SECRET.
func buildMailResults(cfg *config.Config, store *postgres.Store) (*mailresults.Service, http.Handler) {
	svc := mailresults.New(store, store, time.Now)
	if !cfg.Recovery.WebhookEnabled() {
		slog.Warn("resultados de Resend apagados: falta RESEND_WEBHOOK_SECRET")
		return svc, nil
	}
	v, err := resend.NewWebhookVerifier(cfg.Recovery.WebhookSecret)
	if err != nil {
		slog.Error("la clave del webhook de Resend no sirve; no se puede arrancar", "error", err)
		os.Exit(1)
	}
	slog.Info("resultados de Resend listos", "path", resend.WebhookPath)
	return svc, resend.WebhookHandler(v, svc, time.Now)
}
