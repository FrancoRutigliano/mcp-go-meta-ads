// Package purchasemail es el mail que sale solo después de cada compra
// pagada (DECISIONES.md #60): Duet escribe una plantilla, Franco la aprueba
// una vez con su código y desde ahí cada pedido pagado recibe el mail con un
// cupón único de 10 % para la próxima compra.
package purchasemail

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// TemplateStatus es el estado de una plantilla.
type TemplateStatus string

const (
	// TemplatePending: propuesta, espera el código de Franco.
	TemplatePending TemplateStatus = "pending"
	// TemplateActive: aprobada; es la que sale con cada compra. Hay una sola.
	TemplateActive TemplateStatus = "active"
	// TemplateReplaced: estuvo activa hasta que Franco aprobó otra.
	TemplateReplaced TemplateStatus = "replaced"
	// TemplateStopped: Franco apagó el mail post compra.
	TemplateStopped TemplateStatus = "stopped"
)

// ApprovalTTL es lo que dura una propuesta sin aprobar: lo mismo que el link.
const ApprovalTTL = 48 * time.Hour

const (
	maxSubjectRunes = 150
	maxBodyRunes    = 5000
)

// Errores de la plantilla. Los mensajes los lee Duet o Franco.
var (
	ErrInvalidTemplate = errors.New("plantilla del mail post compra inválida")
	ErrNotPending      = errors.New("la plantilla ya no está pendiente de aprobación")
	ErrApprovalExpired = errors.New("la propuesta venció: pedile a Duet una nueva")
	ErrNotActive       = errors.New("esa plantilla no es la que está activa")
	ErrDailyCapReached = errors.New("se llegó al tope diario de mails post compra")
)

// Template es el asunto y el texto que van en todos los mails post compra.
// El saludo, los productos, el cupón y el botón los pone el servidor.
type Template struct {
	ID         int64
	Subject    string
	Body       string
	Status     TemplateStatus
	CreatedAt  time.Time
	ApprovedBy string
	ApprovedAt *time.Time // desde acá cuentan las compras que reciben el mail
	StoppedBy  string
	StoppedAt  *time.Time
}

// NewTemplate valida el borrador de Duet y arma la plantilla pendiente.
func NewTemplate(subject, body string, now time.Time) (Template, error) {
	subject = strings.TrimSpace(subject)
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	switch {
	case subject == "":
		return Template{}, fmt.Errorf("%w: falta el asunto", ErrInvalidTemplate)
	case utf8.RuneCountInString(subject) > maxSubjectRunes:
		return Template{}, fmt.Errorf("%w: el asunto pasa los %d caracteres", ErrInvalidTemplate, maxSubjectRunes)
	case strings.ContainsAny(subject, "\r\n"):
		return Template{}, fmt.Errorf("%w: el asunto va en una sola línea", ErrInvalidTemplate)
	case body == "":
		return Template{}, fmt.Errorf("%w: falta el cuerpo", ErrInvalidTemplate)
	case utf8.RuneCountInString(body) > maxBodyRunes:
		return Template{}, fmt.Errorf("%w: el cuerpo pasa los %d caracteres", ErrInvalidTemplate, maxBodyRunes)
	}
	return Template{Subject: subject, Body: body, Status: TemplatePending, CreatedAt: now}, nil
}

// Expired dice si la propuesta venció sin aprobarse.
func (t Template) Expired(now time.Time) bool {
	return t.Status == TemplatePending && now.Sub(t.CreatedAt) >= ApprovalTTL
}

// Approved devuelve la plantilla activada por identity en at.
func (t Template) Approved(identity string, at time.Time) Template {
	t.Status, t.ApprovedBy, t.ApprovedAt = TemplateActive, identity, &at
	return t
}

// Stopped devuelve la plantilla apagada por identity en at.
func (t Template) Stopped(identity string, at time.Time) Template {
	t.Status, t.StoppedBy, t.StoppedAt = TemplateStopped, identity, &at
	return t
}
