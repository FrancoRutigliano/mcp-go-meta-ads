// Package totp verifica las aprobaciones de Franco con un código de 6 dígitos
// de una app de autenticación (TOTP, RFC 6238). Implementa
// registryapp.ApprovalVerifier (DECISIONES.md #24).
package totp

import (
	"context"
	"crypto/subtle"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/pquerna/otp"
	pqtotp "github.com/pquerna/otp/totp"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
)

const (
	// Identity es lo que queda guardado como approved_by.
	Identity = "franco (código de 6 dígitos)"
	// MaxFailures códigos incorrectos dentro de FailureWindow bloquean las
	// aprobaciones hasta que pase la ventana: con 6 dígitos, probar al azar
	// tendría que ser imposible.
	MaxFailures   = 5
	FailureWindow = 15 * time.Minute

	periodSeconds  = 30
	skewSteps      = 1  // acepta el código anterior y el siguiente (relojes desfasados)
	minSecretBytes = 16 // 128 bits
	codeDigits     = 6
)

// ErrInvalidSecret: APPROVAL_TOTP_SECRET no es una clave usable.
var ErrInvalidSecret = errors.New("totp: APPROVAL_TOTP_SECRET no es una clave base32 de al menos 128 bits")

// StepStore guarda el último paso de 30 segundos usado, para que un código no
// sirva dos veces. ConsumeApprovalStep devuelve false si step no es posterior
// al último usado.
type StepStore interface {
	ConsumeApprovalStep(ctx context.Context, step int64) (bool, error)
}

// Verifier valida códigos TOTP de un solo uso.
type Verifier struct {
	secret string
	steps  StepStore
	now    func() time.Time

	mu       sync.Mutex
	failures []time.Time
}

var _ registryapp.ApprovalVerifier = (*Verifier)(nil)

// New valida la clave y construye el verificador.
func New(secret string, steps StepStore, now func() time.Time) (*Verifier, error) {
	clean := NormalizeSecret(secret)
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(clean)
	if err != nil || len(raw) < minSecretBytes {
		return nil, ErrInvalidSecret
	}
	if steps == nil {
		return nil, errors.New("totp: falta dónde guardar los códigos usados")
	}
	return &Verifier{secret: clean, steps: steps, now: now}, nil
}

// NormalizeSecret saca espacios y relleno y pasa a mayúsculas, como muestran
// la clave las apps de autenticación.
func NormalizeSecret(secret string) string {
	s := strings.ToUpper(strings.Join(strings.Fields(secret), ""))
	return strings.TrimRight(s, "=")
}

// Verify acepta el pedido sólo si Proof es un código vigente que no se usó.
func (v *Verifier) Verify(ctx context.Context, r registryapp.ApprovalRequest) (string, error) {
	now := v.now()
	// El intento se reserva antes de comparar, en la misma sección crítica que
	// cuenta los anteriores: N llamadas en paralelo no suman N intentos.
	if !v.reserveAttempt(now) {
		return "", fmt.Errorf("%w: demasiados códigos incorrectos, esperá %d minutos", registryapp.ErrApprovalUnverified, int(FailureWindow.Minutes()))
	}
	code := strings.TrimSpace(r.Proof)
	step, ok := v.match(code, now)
	if !ok {
		return "", fmt.Errorf("%w: código incorrecto o vencido", registryapp.ErrApprovalUnverified)
	}
	v.forgetAttempt(now)
	fresh, err := v.steps.ConsumeApprovalStep(ctx, step)
	if err != nil {
		return "", fmt.Errorf("no se pudo registrar el código usado: %w", err)
	}
	if !fresh {
		return "", fmt.Errorf("%w: ese código ya se usó, esperá el próximo", registryapp.ErrApprovalUnverified)
	}
	return Identity, nil
}

// match devuelve el paso de 30 segundos al que corresponde el código.
func (v *Verifier) match(code string, now time.Time) (int64, bool) {
	if !isDigits(code, codeDigits) {
		return 0, false
	}
	current := now.Unix() / periodSeconds
	for d := int64(-skewSteps); d <= skewSteps; d++ {
		step := current + d
		want, err := pqtotp.GenerateCodeCustom(v.secret, time.Unix(step*periodSeconds, 0),
			pqtotp.ValidateOpts{Period: periodSeconds, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// reserveAttempt cuenta el intento como fallido de entrada; si el código
// resulta bueno, forgetAttempt lo descuenta.
func (v *Verifier) reserveAttempt(now time.Time) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	pending := recent(v.failures, now)
	if len(pending) >= MaxFailures {
		v.failures = pending
		return false
	}
	v.failures = append(pending, now)
	return true
}

func (v *Verifier) forgetAttempt(now time.Time) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for i := len(v.failures) - 1; i >= 0; i-- {
		if v.failures[i].Equal(now) {
			v.failures = append(append([]time.Time{}, v.failures[:i]...), v.failures[i+1:]...)
			return
		}
	}
}

// recent devuelve sólo los fallos dentro de la ventana (copia nueva).
func recent(failures []time.Time, now time.Time) []time.Time {
	out := make([]time.Time, 0, len(failures))
	for _, f := range failures {
		if now.Sub(f) < FailureWindow {
			out = append(out, f)
		}
	}
	return out
}

func isDigits(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
