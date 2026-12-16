package recovery

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"
)

// Status es el estado de un mail de recuperación.
type Status string

const (
	// StatusPending: propuesto, espera el código de Franco.
	StatusPending Status = "pending"
	// StatusSending: aprobado, se está mandando.
	StatusSending Status = "sending"
	// StatusSent: Resend lo aceptó.
	StatusSent Status = "sent"
	// StatusUncertain: no se sabe si salió (se cortó la conexión con Resend).
	// Cuenta como enviado: nunca se reintenta.
	StatusUncertain Status = "uncertain"
	// StatusSkipped: aprobado pero no se mandó (ya compró, se dio de baja,
	// carrito viejo). No se le vuelve a escribir.
	StatusSkipped Status = "skipped"
	// StatusFailed: no salió (Resend o el cupón lo rechazaron). Se puede
	// proponer de nuevo.
	StatusFailed Status = "failed"
	// StatusExpired: nadie lo aprobó a tiempo. Se puede proponer de nuevo.
	StatusExpired Status = "expired"
)

// ApprovalTTL es lo que dura una propuesta sin aprobar: lo mismo que el link.
const ApprovalTTL = 48 * time.Hour

const (
	maxSubjectRunes = 150
	maxBodyRunes    = 5000
)

// Blocks dice si un mail en este estado impide proponer otro al mismo
// carrito: uno por carrito, nunca reenviar.
func (s Status) Blocks() bool {
	switch s {
	case StatusPending, StatusSending, StatusSent, StatusUncertain, StatusSkipped:
		return true
	default:
		return false
	}
}

// Errores de la recuperación. Los mensajes los lee Duet o Franco.
var (
	ErrInvalidDraft    = errors.New("mail de recuperación inválido")
	ErrNotRecoverable  = errors.New("a este carrito no se le puede escribir")
	ErrAlreadyProposed = errors.New("este carrito ya tiene un mail propuesto o enviado: se manda uno solo por carrito")
	ErrUnsubscribed    = errors.New("esa persona se dio de baja: no se le escribe más")
	ErrDailyCapReached = errors.New("se llegó al tope diario de mails de recuperación")
	ErrNotPending      = errors.New("el mail ya no está pendiente de aprobación")
	ErrApprovalExpired = errors.New("la propuesta venció: pedile a Duet una nueva")
	// ErrMailRejected: el proveedor rechazó el mail y seguro no salió.
	ErrMailRejected = errors.New("el proveedor de mail rechazó el envío")
	// ErrMailRateLimited: el proveedor pidió bajar el ritmo (429). También es
	// ErrMailRejected: el mail seguro no salió y se puede volver a intentar.
	ErrMailRateLimited = errors.New("el proveedor de mail pidió esperar")
)

// Draft es lo que escribe Duet para un carrito.
type Draft struct {
	CheckoutID int64
	Subject    string
	Body       string
	// CouponPercent: 0 = sin cupón; si no, CouponPercent (DECISIONES.md #55).
	CouponPercent int
}

// Normalize saca espacios de los bordes y unifica los saltos de línea.
func (d Draft) Normalize() Draft {
	d.Subject = strings.TrimSpace(d.Subject)
	d.Body = strings.TrimSpace(strings.ReplaceAll(d.Body, "\r\n", "\n"))
	return d
}

// Validate revisa el borrador contra el carrito. El link para volver al
// carrito no hace falta en el cuerpo: lo pone la plantilla en el botón.
func (d Draft) Validate(c Checkout) error {
	switch {
	case d.CheckoutID <= 0:
		return fmt.Errorf("%w: falta el id del carrito", ErrInvalidDraft)
	case d.Subject == "":
		return fmt.Errorf("%w: falta el asunto", ErrInvalidDraft)
	case utf8.RuneCountInString(d.Subject) > maxSubjectRunes:
		return fmt.Errorf("%w: el asunto pasa los %d caracteres", ErrInvalidDraft, maxSubjectRunes)
	case strings.ContainsAny(d.Subject, "\r\n"):
		return fmt.Errorf("%w: el asunto va en una sola línea", ErrInvalidDraft)
	case d.Body == "":
		return fmt.Errorf("%w: falta el cuerpo", ErrInvalidDraft)
	case utf8.RuneCountInString(d.Body) > maxBodyRunes:
		return fmt.Errorf("%w: el cuerpo pasa los %d caracteres", ErrInvalidDraft, maxBodyRunes)
	case c.RecoveryURL == "":
		return fmt.Errorf("%w: el carrito no tiene link para volver", ErrNotRecoverable)
	}
	return validateCoupon(d.CouponPercent, c)
}

// NormalizeAddress pasa un mail a minúsculas y sin espacios; "" si no es una
// dirección válida.
func NormalizeAddress(raw string) string {
	a, err := mail.ParseAddress(strings.TrimSpace(raw))
	if err != nil || a.Name != "" {
		return ""
	}
	return strings.ToLower(a.Address)
}

// Email es un mail de recuperación, desde que se propone hasta que sale.
type Email struct {
	ID          int64
	CheckoutID  int64
	To          string
	ContactName string
	Subject     string
	Body        string
	// CouponPercent es el descuento pedido; CouponID y CouponCode son el
	// cupón que se creó en Tiendanube al aprobar (0 y "" hasta entonces).
	CouponPercent int
	CouponID      int64
	CouponCode    string
	CheckoutURL   string
	// Foto del carrito al proponer: el mail que sale es el que Franco vio.
	CheckoutSubtotal int64 // centavos de pesos
	CheckoutShipping int64 // centavos de pesos
	CheckoutTotal    int64 // centavos de pesos
	Items            []Item
	Status           Status
	CreatedAt        time.Time
	ApprovedBy       string
	ApprovedAt       *time.Time
	AttemptedAt      *time.Time
	SentAt           *time.Time
	ProviderID       string // id del mail en Resend
	Detail           string // por qué no salió, si no salió
}

// Expired dice si la propuesta pendiente venció.
func (e Email) Expired(now time.Time) bool {
	return e.Status == StatusPending && now.Sub(e.CreatedAt) >= ApprovalTTL
}

// NewEmail arma la propuesta pendiente a partir del carrito y el borrador.
func NewEmail(c Checkout, d Draft, now time.Time) Email {
	return Email{
		CheckoutID: c.ID, To: NormalizeAddress(c.ContactEmail), ContactName: c.ContactName,
		Subject: d.Subject, Body: d.Body, CouponPercent: d.CouponPercent, CheckoutURL: c.RecoveryURL,
		CheckoutSubtotal: c.Subtotal.Cents, CheckoutShipping: c.Shipping.Cents, CheckoutTotal: c.Total.Cents,
		Items: append([]Item(nil), c.Items...), Status: StatusPending, CreatedAt: now,
	}
}

// ProductNames son los nombres de los productos, con la variante si tiene.
func (e Email) ProductNames() []string {
	names := make([]string, 0, len(e.Items))
	for _, it := range e.Items {
		names = append(names, it.Label())
	}
	return names
}

// WithStatus devuelve una copia en el estado nuevo, con el detalle dado.
func (e Email) WithStatus(s Status, detail string) Email {
	e.Status = s
	e.Detail = detail
	return e
}
