// Package mailevent son los resultados de los mails que avisa Resend:
// entregas, aperturas, clics, rebotes y quejas (DECISIONES.md #58).
package mailevent

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Kind es el tipo de resultado.
type Kind string

const (
	Sent            Kind = "sent"
	Delivered       Kind = "delivered"
	DeliveryDelayed Kind = "delivery_delayed"
	Bounced         Kind = "bounced"
	Complained      Kind = "complained"
	Opened          Kind = "opened"
	Clicked         Kind = "clicked"
	Failed          Kind = "failed"
	Suppressed      Kind = "suppressed"
)

// resendKinds son los tipos de Resend que se guardan; el resto se ignora.
var resendKinds = map[string]Kind{
	"email.sent":             Sent,
	"email.delivered":        Delivered,
	"email.delivery_delayed": DeliveryDelayed,
	"email.bounced":          Bounced,
	"email.complained":       Complained,
	"email.opened":           Opened,
	"email.clicked":          Clicked,
	"email.failed":           Failed,
	"email.suppressed":       Suppressed,
}

// ParseKind traduce el tipo de Resend. false = no es un resultado de un mail
// que mandamos (mails recibidos, contactos, dominios): se ignora.
func ParseKind(raw string) (Kind, bool) {
	k, ok := resendKinds[raw]
	return k, ok
}

// PermanentBounce es el rebote de una dirección que no existe.
const PermanentBounce = "Permanent"

const (
	maxIDLen     = 200
	maxTextRunes = 500
)

// ErrInvalidEvent es un aviso de Resend que no se puede guardar.
var ErrInvalidEvent = errors.New("aviso de Resend inválido")

// Event es un resultado de un mail. No guarda la dirección: sólo hace falta
// para dar de baja y eso se hace al recibirlo.
type Event struct {
	ID         string // id del aviso; Resend reintenta con el mismo
	EmailID    string // id del mail en Resend (provider_id)
	Kind       Kind
	At         time.Time
	Link       string // el link del clic
	BounceType string // Permanent o Temporary
	Detail     string // motivo del rebote o del error
}

// Validate revisa lo mínimo para guardarlo.
func (e Event) Validate() error {
	switch {
	case e.ID == "" || len(e.ID) > maxIDLen:
		return fmt.Errorf("%w: falta el id del aviso o es muy largo", ErrInvalidEvent)
	case e.EmailID == "" || len(e.EmailID) > maxIDLen:
		return fmt.Errorf("%w: falta el id del mail o es muy largo", ErrInvalidEvent)
	case e.Kind == "":
		return fmt.Errorf("%w: falta el tipo", ErrInvalidEvent)
	case e.At.IsZero():
		return fmt.Errorf("%w: falta la fecha", ErrInvalidEvent)
	}
	return nil
}

// StopsMailing dice si la dirección no tiene que recibir más mails: se quejó
// de spam o rebotó porque no existe.
func (e Event) StopsMailing() bool {
	return e.Kind == Complained || (e.Kind == Bounced && strings.EqualFold(e.BounceType, PermanentBounce))
}

// Clip corta los textos largos que vienen de afuera.
func (e Event) Clip() Event {
	e.Link = clip(e.Link)
	e.Detail = clip(e.Detail)
	e.BounceType = clip(e.BounceType)
	return e
}

func clip(s string) string {
	r := []rune(s)
	if len(r) <= maxTextRunes {
		return s
	}
	return string(r[:maxTextRunes])
}
