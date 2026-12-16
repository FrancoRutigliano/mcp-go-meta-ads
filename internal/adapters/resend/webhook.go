package resend

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/mailevent"
)

// Los avisos de Resend llegan firmados con el esquema de Svix (DECISIONES.md
// #58): HMAC-SHA256 de "id.timestamp.cuerpo" con la clave del webhook.
const (
	headerID        = "svix-id"
	headerTimestamp = "svix-timestamp"
	headerSignature = "svix-signature"
	secretPrefix    = "whsec_"
	signatureV1     = "v1,"
	// webhookTolerance es cuánto puede diferir la hora del aviso de la
	// nuestra; corta la reutilización de un aviso viejo.
	webhookTolerance = 5 * time.Minute
)

var (
	// ErrBadSignature: el aviso no viene de Resend o es viejo.
	ErrBadSignature = errors.New("resend: firma del aviso inválida")
	// ErrIgnoredEvent: el aviso no es un resultado de un mail que mandamos.
	ErrIgnoredEvent = errors.New("resend: aviso que no se guarda")
)

// WebhookVerifier comprueba que un aviso venga de Resend.
type WebhookVerifier struct{ key []byte }

// NewWebhookVerifier toma la clave del webhook (whsec_...).
func NewWebhookVerifier(secret string) (*WebhookVerifier, error) {
	raw, ok := strings.CutPrefix(strings.TrimSpace(secret), secretPrefix)
	if !ok || raw == "" {
		return nil, errors.New("resend: la clave del webhook empieza con whsec_")
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("resend: la clave del webhook no es válida: %w", err)
	}
	return &WebhookVerifier{key: key}, nil
}

// CheckHeaders revisa las cabeceras y la hora sin leer el cuerpo: corta
// antes a quien no viene de Resend.
func CheckHeaders(h http.Header, now time.Time) error {
	id, ts, sigs := h.Get(headerID), h.Get(headerTimestamp), h.Get(headerSignature)
	if id == "" || ts == "" || sigs == "" {
		return fmt.Errorf("%w: faltan cabeceras", ErrBadSignature)
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: hora inválida", ErrBadSignature)
	}
	if d := now.Sub(time.Unix(sec, 0)); d > webhookTolerance || d < -webhookTolerance {
		return fmt.Errorf("%w: el aviso es de otra hora", ErrBadSignature)
	}
	return nil
}

// Verify revisa la firma y la hora del aviso.
func (v *WebhookVerifier) Verify(h http.Header, body []byte, now time.Time) error {
	if err := CheckHeaders(h, now); err != nil {
		return err
	}
	id, ts, sigs := h.Get(headerID), h.Get(headerTimestamp), h.Get(headerSignature)
	mac := hmac.New(sha256.New, v.key)
	mac.Write([]byte(id + "." + ts + "."))
	mac.Write(body)
	want := mac.Sum(nil)
	for _, s := range strings.Fields(sigs) {
		got, ok := strings.CutPrefix(s, signatureV1)
		if !ok {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(got)
		if err == nil && hmac.Equal(raw, want) {
			return nil
		}
	}
	return fmt.Errorf("%w: no coincide", ErrBadSignature)
}

type webhookPayload struct {
	Type      string `json:"type"`
	CreatedAt string `json:"created_at"`
	Data      struct {
		EmailID string `json:"email_id"`
		Click   struct {
			Link string `json:"link"`
		} `json:"click"`
		Bounce struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"bounce"`
		Failed struct {
			Reason string `json:"reason"`
		} `json:"failed"`
	} `json:"data"`
}

// ParseEvent lee un aviso ya verificado. No lee la dirección: para dar de
// baja se usa la de nuestra base. ErrIgnoredEvent si no es un resultado de un
// mail que mandamos.
func ParseEvent(h http.Header, body []byte) (mailevent.Event, error) {
	var p webhookPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return mailevent.Event{}, fmt.Errorf("%w: %w", mailevent.ErrInvalidEvent, err)
	}
	kind, ok := mailevent.ParseKind(p.Type)
	if !ok {
		return mailevent.Event{}, ErrIgnoredEvent
	}
	at, err := time.Parse(time.RFC3339Nano, p.CreatedAt)
	if err != nil {
		return mailevent.Event{}, fmt.Errorf("%w: fecha %q", mailevent.ErrInvalidEvent, p.CreatedAt)
	}
	e := mailevent.Event{
		ID: h.Get(headerID), EmailID: p.Data.EmailID, Kind: kind, At: at.UTC(),
		Link: p.Data.Click.Link, BounceType: p.Data.Bounce.Type, Detail: p.Data.Bounce.Message,
	}
	if e.Detail == "" {
		e.Detail = p.Data.Failed.Reason
	}
	if err := e.Validate(); err != nil {
		return mailevent.Event{}, err
	}
	return e.Clip(), nil
}
