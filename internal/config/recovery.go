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
)

// RecoveryConfig son los mails de recuperación de carritos (DECISIONES.md #46).
type RecoveryConfig struct {
	ResendAPIKey string // secreto — nunca se loguea
	FromEmail    string
	DailyCap     int
}

// Enabled indica si se pueden mandar mails.
func (r RecoveryConfig) Enabled() bool { return r.ResendAPIKey != "" }

func loadRecovery(getenv func(string) string) (RecoveryConfig, error) {
	r := RecoveryConfig{
		ResendAPIKey: strings.TrimSpace(getenv("RESEND_API_KEY")),
		FromEmail:    strings.TrimSpace(getenv("RECOVERY_FROM_EMAIL")),
		DailyCap:     defaultRecoveryDailyCap,
	}
	if raw := strings.TrimSpace(getenv("RECOVERY_DAILY_CAP")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxRecoveryDailyCap {
			return RecoveryConfig{}, fmt.Errorf("config: RECOVERY_DAILY_CAP va de 1 a %d", maxRecoveryDailyCap)
		}
		r.DailyCap = n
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
	return fmt.Sprintf("%s, tope %d por día", r.FromEmail, r.DailyCap)
}
