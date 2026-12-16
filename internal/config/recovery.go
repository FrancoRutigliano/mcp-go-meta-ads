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
}

// WebhookEnabled indica si se reciben los resultados de Resend.
func (r RecoveryConfig) WebhookEnabled() bool { return r.WebhookSecret != "" }

// Enabled indica si se pueden mandar mails.
func (r RecoveryConfig) Enabled() bool { return r.ResendAPIKey != "" }

func loadRecovery(getenv func(string) string) (RecoveryConfig, error) {
	r := RecoveryConfig{
		ResendAPIKey:  strings.TrimSpace(getenv("RESEND_API_KEY")),
		FromEmail:     strings.TrimSpace(getenv("RECOVERY_FROM_EMAIL")),
		DailyCap:      defaultRecoveryDailyCap,
		WebhookSecret: strings.TrimSpace(getenv("RESEND_WEBHOOK_SECRET")),
	}
	if raw := strings.TrimSpace(getenv("RECOVERY_DAILY_CAP")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxRecoveryDailyCap {
			return RecoveryConfig{}, fmt.Errorf("config: RECOVERY_DAILY_CAP va de 1 a %d", maxRecoveryDailyCap)
		}
		r.DailyCap = n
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

func (r RecoveryConfig) state() string {
	if !r.Enabled() {
		return "apagado"
	}
	results := "sin resultados de Resend"
	if r.WebhookEnabled() {
		results = "con resultados de Resend"
	}
	return fmt.Sprintf("%s, tope %d por día, %s", r.FromEmail, r.DailyCap, results)
}
