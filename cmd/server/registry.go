package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/approvalweb"
	mcpadapter "github.com/mashats/meta-ads-manager/internal/adapters/mcp"
	"github.com/mashats/meta-ads-manager/internal/adapters/postgres"
	"github.com/mashats/meta-ads-manager/internal/adapters/totp"
	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/app/brake"
	"github.com/mashats/meta-ads-manager/internal/app/campaignapp"
	"github.com/mashats/meta-ads-manager/internal/app/creativeapp"
	"github.com/mashats/meta-ads-manager/internal/app/customerapp"
	"github.com/mashats/meta-ads-manager/internal/app/guards"
	"github.com/mashats/meta-ads-manager/internal/app/maillearnings"
	"github.com/mashats/meta-ads-manager/internal/app/mailquotaapp"
	"github.com/mashats/meta-ads-manager/internal/app/mailresults"
	"github.com/mashats/meta-ads-manager/internal/app/purchasemailapp"
	"github.com/mashats/meta-ads-manager/internal/app/recoveryapp"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/config"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

const (
	migrateTimeout = 30 * time.Second
	brakeInterval  = time.Hour
	// purchaseInterval: cada cuánto se buscan compras pagadas para el mail post compra.
	purchaseInterval = 15 * time.Minute
	// approvalLinkTTL coincide con lo que dura una aprobación (DECISIONES.md #18).
	approvalLinkTTL = 48 * time.Hour
)

// registryParts es lo que arma buildRegistry. Todo en nil si el registro está
// apagado; pages y links en nil si la página de aprobación está apagada.
type registryParts struct {
	svc   *registryapp.Service
	gate  app.ExecutionGate
	brake brake.Store
	pages http.Handler
	links mcpadapter.ApprovalLinks
	// recovery y recoveryLinks: mails de carritos abandonados; nil si falta
	// Resend, Tiendanube o la página de aprobación.
	recovery      *recoveryapp.Service
	recoveryLinks mcpadapter.RecoveryLinks
	// mailResults y mailWebhook: resultados de Resend; mailWebhook nil sin
	// RESEND_WEBHOOK_SECRET.
	mailResults *mailresults.Service
	mailWebhook http.Handler
	// mailLearnings son las lecciones de los mails; van con los mails.
	mailLearnings *maillearnings.Service
	// purchase y purchaseLinks: el mail post compra; van con los mails.
	purchase      *purchasemailapp.Service
	purchaseLinks mcpadapter.PurchaseLinks
	// campaigns y campaignLinks: el mail de campaña A/B; van con los mails.
	campaigns     *campaignapp.Service
	campaignLinks mcpadapter.CampaignLinks
	// mailQuota y mailQuotaLinks: los cupos de mails; van con los mails.
	mailQuota      *mailquotaapp.Service
	mailQuotaLinks mcpadapter.MailQuotaLinks
	// creatives y creativeLinks: el bucket de los creativos; nil si faltan
	// las variables S3_* o la página de aprobación.
	creatives     *creativeapp.Service
	creativeLinks mcpadapter.CreativeLinks
	// objects es el bucket (nil si está apagado) y linker registra qué
	// anuncio usa cada archivo (nil sin base).
	objects ports.ObjectStore
	linker  app.CreativeLinker
	// mixer pone sonido a los videos; nil sin FFmpeg o sin bucket.
	mixer *creativeapp.Mixer
	// frames saca cuadros de los videos; nil sin FFmpeg o sin bucket.
	frames *creativeapp.FrameReader
	// customers es la copia de clientes; nil sin Tiendanube o sin la clave
	// secreta de la app.
	customers *customerapp.Service
	close     func()
}

// buildRegistry abre la base del registro y aplica las migraciones. Sin
// DATABASE_URL el registro queda apagado y se avisa en el log. Si la URL está
// pero la base no responde, no se arranca: un registro roto en silencio haría
// que los frenos fallen sin explicación.
func buildRegistry(cfg *config.Config, stock ports.StockChecker, ads registryapp.AdReader) registryParts {
	if cfg.DatabaseURL == "" {
		slog.Warn("DATABASE_URL vacía: el registro compartido está apagado y sus herramientas no se publican")
		return registryParts{close: func() {}}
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
	svc := registryapp.New(store, verifier, cfg.Timezone, time.Now).WithAdReader(ads)
	gate := guards.New(guards.Deps{Recs: store, Spend: store, Claimer: store, Stock: stock, Log: store},
		cfg.Timezone, time.Now)
	slog.Info("registro compartido listo", "timezone", cfg.Timezone.String(), "approvals", mode)
	parts := registryParts{svc: svc, gate: gate, brake: store, linker: store, close: func() {
		if err := db.Close(); err != nil {
			slog.Error("no se pudo cerrar la base del registro", "error", err)
		}
	}}
	parts.customers = buildCustomers(cfg, store)
	approvalPages(cfg, svc, store, verifier, ads, &parts)
	return parts
}

// approvalPages arma la página donde Franco aprueba con su código
// (DECISIONES.md #35) y, si se puede, los mails de recuperación y los borrados
// del bucket. Necesita la clave del código y la URL pública; sin alguna de las
// dos queda apagada y el agente no recibe links.
func approvalPages(cfg *config.Config, svc *registryapp.Service, store *postgres.Store, verifier registryapp.ApprovalVerifier,
	ads registryapp.AdReader, parts *registryParts) {
	if cfg.ApprovalTOTPSecret == "" || cfg.PublicURL == "" {
		slog.Warn("página de aprobación apagada: falta APPROVAL_TOTP_SECRET o PUBLIC_URL")
		return
	}
	key := approvalweb.DeriveKey(totp.NormalizeSecret(cfg.ApprovalTOTPSecret))
	signer, err := approvalweb.NewSigner(key, approvalLinkTTL, time.Now)
	if err != nil {
		slog.Error("no se pudo armar la página de aprobación; no se puede arrancar", "error", err)
		os.Exit(1)
	}
	links := approvalweb.NewLinks(cfg.PublicURL, signer)
	slog.Info("página de aprobación lista", "url", cfg.PublicURL+approvalweb.PathApprove)
	var opts []approvalweb.Option
	// El bucket va primero: el mail de campaña saca de ahí su imagen principal.
	cr, objects := buildCreatives(cfg, store, verifier, ads)
	if cr != nil {
		opts = append(opts, approvalweb.WithCreatives(cr), approvalweb.WithUploads(cr))
		parts.creatives, parts.creativeLinks, parts.objects = cr, links, objects
		parts.mixer, parts.frames = buildMedia(objects, store)
	}
	if mails, ok := buildRecovery(cfg, store, verifier, links, objects); ok {
		opts = append(opts, approvalweb.WithRecovery(mails.recovery), approvalweb.WithRecoveryBatches(mails.recovery),
			approvalweb.WithPurchaseMail(mails.purchase), approvalweb.WithCampaigns(mails.campaigns),
			approvalweb.WithMailQuota(mails.quota))
		parts.recovery, parts.recoveryLinks = mails.recovery, links
		parts.purchase, parts.purchaseLinks = mails.purchase, links
		parts.campaigns, parts.campaignLinks = mails.campaigns, links
		parts.mailQuota, parts.mailQuotaLinks = mails.quota, links
		parts.mailResults, parts.mailWebhook = buildMailResults(cfg, store)
		parts.mailLearnings = maillearnings.New(store, time.Now)
	}
	parts.pages = approvalweb.NewHandler(signer, svc, cfg.PublicURL, slog.Default(), opts...)
	parts.links = links
}

// approvalVerifier elige cómo se verifican las aprobaciones. Sin clave, se
// rechaza todo (DECISIONES.md #3). Con una clave inválida no se arranca: sería
// un freno roto que nadie ve.
func approvalVerifier(cfg *config.Config, steps totp.Store) (registryapp.ApprovalVerifier, string) {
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
