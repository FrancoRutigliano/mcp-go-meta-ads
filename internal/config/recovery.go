package config

import (
	"errors"
	"fmt"
	"net/mail"
	"strconv"
	"strings"
)

const (
	// defaultRecoveryDailyCap es lo que permite el plan gratis de Resend.
	defaultRecoveryDailyCap = 100
	maxRecoveryDailyCap     = 1000
	// defaultPurchaseDailyCap es el tope del mail post compra (DECISIONES.md
	// #60): sobra para las compras de un día y deja lugar en Resend.
	defaultPurchaseDailyCap = 30
	// defaultCampaignDailyCap es el tope del mail de campaña (DECISIONES.md
	// #62): el plan de Duet manda hasta 90 por día.
	defaultCampaignDailyCap = 90
)

var (
	// ErrRecoveryIncomplete: hay sólo una de las dos variables de Resend.
	ErrRecoveryIncomplete = errors.New("config: RESEND_API_KEY y RECOVERY_FROM_EMAIL van juntas")
	// ErrRecoveryFrom: RECOVERY_FROM_EMAIL no es una dirección.
	ErrRecoveryFrom = errors.New("config: RECOVERY_FROM_EMAIL no es una dirección de mail (ej. Más Hats <hola@mashats.com>)")
	// ErrRecoveryWebhookSecret: la clave del webhook de Resend no sirve.
	ErrRecoveryWebhookSecret = errors.New("config: RESEND_WEBHOOK_SECRET empieza con whsec_ y va con RESEND_API_KEY")
)

// RecoveryConfig son los mails de recuperación de carritos (DECISIONES.md #46).
type RecoveryConfig struct {
	ResendAPIKey string // secreto — nunca se loguea
	FromEmail    string
	DailyCap     int
	// WebhookSecret firma los avisos de Resend (DECISIONES.md #58). Vacío =
	// no se reciben resultados. Secreto — nunca se loguea.
	WebhookSecret string
	// PurchaseDailyCap es el tope diario del mail post compra.
	PurchaseDailyCap int
	// CampaignDailyCap es el tope diario de los mails de campaña, entre todas.
	CampaignDailyCap int
}

// WebhookEnabled indica si se reciben los resultados de Resend.
func (r RecoveryConfig) WebhookEnabled() bool { return r.WebhookSecret != "" }

// Enabled indica si se pueden mandar mails.
func (r RecoveryConfig) Enabled() bool { return r.ResendAPIKey != "" }

func loadRecovery(getenv func(string) string) (RecoveryConfig, error) {
	r := RecoveryConfig{
		ResendAPIKey:     strings.TrimSpace(getenv("RESEND_API_KEY")),
		FromEmail:        strings.TrimSpace(getenv("RECOVERY_FROM_EMAIL")),
		DailyCap:         defaultRecoveryDailyCap,
		WebhookSecret:    strings.TrimSpace(getenv("RESEND_WEBHOOK_SECRET")),
		PurchaseDailyCap: defaultPurchaseDailyCap,
		CampaignDailyCap: defaultCampaignDailyCap,
	}
	var err error
	if r.DailyCap, err = dailyCap(getenv, "RECOVERY_DAILY_CAP", r.DailyCap); err != nil {
		return RecoveryConfig{}, err
	}
	if r.PurchaseDailyCap, err = dailyCap(getenv, "PURCHASE_MAIL_DAILY_CAP", r.PurchaseDailyCap); err != nil {
		return RecoveryConfig{}, err
	}
	if r.CampaignDailyCap, err = dailyCap(getenv, "CAMPAIGN_MAIL_DAILY_CAP", r.CampaignDailyCap); err != nil {
		return RecoveryConfig{}, err
	}
	if r.WebhookSecret != "" && (!strings.HasPrefix(r.WebhookSecret, "whsec_") || r.ResendAPIKey == "") {
		return RecoveryConfig{}, ErrRecoveryWebhookSecret
	}
	if r.ResendAPIKey == "" && r.FromEmail == "" {
		return r, nil
	}
	if r.ResendAPIKey == "" || r.FromEmail == "" {
		return RecoveryConfig{}, ErrRecoveryIncomplete
	}
	if _, err := mail.ParseAddress(r.FromEmail); err != nil {
		return RecoveryConfig{}, ErrRecoveryFrom
	}
	return r, nil
}

// dailyCap lee un tope diario de mails (1 a maxRecoveryDailyCap); vacío = def.
func dailyCap(getenv func(string) string, name string, def int) (int, error) {
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > maxRecoveryDailyCap {
		return 0, fmt.Errorf("config: %s va de 1 a %d", name, maxRecoveryDailyCap)
	}
	return n, nil
}

func (r RecoveryConfig) state() string {
	if !r.Enabled() {
		return "apagado"
	}
	results := "sin resultados de Resend"
	if r.WebhookEnabled() {
		results = "con resultados de Resend"
	}
	return fmt.Sprintf("%s, tope %d por día (post compra %d, campañas %d), %s", r.FromEmail, r.DailyCap, r.PurchaseDailyCap,
		r.CampaignDailyCap, results)
}
