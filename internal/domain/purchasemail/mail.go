package purchasemail

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// Status es el estado de un mail post compra. Hay uno solo por pedido y
// nunca se reintenta.
type Status string

const (
	// StatusSending: el pedido se tomó y el mail se está mandando.
	StatusSending Status = "sending"
	// StatusSent: Resend lo aceptó.
	StatusSent Status = "sent"
	// StatusUncertain: no se sabe si salió. Cuenta como enviado.
	StatusUncertain Status = "uncertain"
	// StatusSkipped: no corresponde mandarlo (baja, sin mail, sin permiso).
	StatusSkipped Status = "skipped"
	// StatusFailed: no salió (Resend o el cupón fallaron).
	StatusFailed Status = "failed"
)

const (
	// CouponPercent es el descuento del cupón para la próxima compra.
	CouponPercent = recovery.CouponPercent
	// CouponValidDays es cuánto dura el cupón desde que sale el mail.
	CouponValidDays = 30
	// LookbackDays: se miran los pedidos creados en estos días; uno que se
	// paga más tarde ya no recibe el mail.
	LookbackDays = 3
)

// Order es lo que hace falta de un pedido pagado para el mail.
type Order struct {
	ID               int64
	Number           int64
	ContactEmail     string
	ContactName      string
	AcceptsMarketing bool
	PaidAt           time.Time
	Total            domain.Money
	Items            []recovery.Item
}

// Mail es el mail post compra de un pedido.
type Mail struct {
	ID          int64
	OrderID     int64
	OrderNumber int64
	TemplateID  int64
	To          string
	ContactName string
	Total       int64 // centavos de pesos
	Items       []recovery.Item
	CouponID    int64
	CouponCode  string
	Status      Status
	Detail      string
	CreatedAt   time.Time
	SentAt      *time.Time
	ProviderID  string // id del mail en Resend
}

// Eligible dice si el pedido tiene que recibir el mail de la plantilla
// activada en activatedAt: sólo compras pagadas después de aprobarla.
func (o Order) Eligible(activatedAt time.Time) bool {
	return o.ID > 0 && !o.PaidAt.IsZero() && !o.PaidAt.Before(activatedAt)
}

// NewMail toma el pedido para mandarle el mail de la plantilla t.
func NewMail(o Order, t Template, now time.Time) Mail {
	return Mail{
		OrderID: o.ID, OrderNumber: o.Number, TemplateID: t.ID, To: recovery.NormalizeAddress(o.ContactEmail),
		ContactName: strings.TrimSpace(o.ContactName), Total: o.Total.Cents,
		Items: append([]recovery.Item(nil), o.Items...), Status: StatusSending, CreatedAt: now,
	}
}

// SkipReason dice por qué no se manda el mail, o "" si se manda.
func (m Mail) SkipReason(o Order) string {
	switch {
	case m.To == "":
		return "el pedido no tiene un mail válido"
	case !o.AcceptsMarketing:
		return "la persona no aceptó recibir novedades"
	}
	return ""
}

// maxDetailRunes acota el motivo guardado: lo lee Duet por la tool.
const maxDetailRunes = 500

// addressLike encuentra direcciones de mail dentro de un mensaje de error.
var addressLike = regexp.MustCompile(`[^\s<>"'(),;:]+@[^\s<>"'(),;:]+\.[A-Za-z]{2,}`)

// WithStatus devuelve el mail con otro estado y su motivo. El motivo puede
// traer texto de Resend o Tiendanube: se tapan las direcciones y se acota.
func (m Mail) WithStatus(s Status, detail string) Mail {
	m.Status, m.Detail = s, CleanDetail(detail)
	return m
}

// CleanDetail tapa las direcciones de mail y acota el texto.
func CleanDetail(detail string) string {
	detail = addressLike.ReplaceAllString(detail, "[mail]")
	if utf8.RuneCountInString(detail) > maxDetailRunes {
		detail = string([]rune(detail)[:maxDetailRunes-1]) + "…"
	}
	return detail
}

// CouponCodes son los códigos a probar, como en el mail de carrito: MARIA10,
// MARIAG10, MARIAG482110 (con el número del pedido).
func (m Mail) CouponCodes() []string {
	return recovery.CouponCodes(m.ContactName, m.OrderID, CouponPercent)
}

// NewCoupon es el cupón de un solo uso que vale CouponValidDays desde from.
func NewCoupon(code string, from time.Time) recovery.Coupon {
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, from.Location())
	return recovery.Coupon{Code: code, Percent: CouponPercent, StartDate: start, EndDate: start.AddDate(0, 0, CouponValidDays)}
}
