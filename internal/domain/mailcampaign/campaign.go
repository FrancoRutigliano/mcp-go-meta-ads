// Package mailcampaign es el mail de campaña a un grupo de clientes
// (DECISIONES.md #62): Duet lo propone con una o dos versiones que cambian
// una sola cosa (asunto, contenido, oferta u horario), Franco lo aprueba con
// su código y el servidor lo manda de a partes, mitad A y mitad B cada día.
package mailcampaign

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Status es el estado de una campaña.
type Status string

const (
	// StatusPending: propuesta, espera el código de Franco.
	StatusPending Status = "pending"
	// StatusSending: aprobada; sale de a partes hasta terminar.
	StatusSending Status = "sending"
	// StatusDone: ya salió a todo el grupo.
	StatusDone Status = "done"
	// StatusStopped: la frenó Franco o el freno automático.
	StatusStopped Status = "stopped"
)

// Variable es lo único que cambia entre la versión A y la B.
type Variable string

const (
	// VarNone: una sola versión, sin prueba.
	VarNone Variable = ""
	// VarSubject: cambia el asunto.
	VarSubject Variable = "asunto"
	// VarContent: cambia el texto, la imagen o los productos.
	VarContent Variable = "contenido"
	// VarOffer: cambia la oferta (sin oferta, descuento o envío gratis).
	VarOffer Variable = "oferta"
	// VarHour: cambia la hora de envío.
	VarHour Variable = "horario"
)

// OfferKind es la oferta de una versión.
type OfferKind string

const (
	// OfferNone: sin cupón.
	OfferNone OfferKind = ""
	// OfferPercent: cupón de descuento en porcentaje.
	OfferPercent OfferKind = "descuento"
	// OfferFreeShipping: cupón de envío gratis.
	OfferFreeShipping OfferKind = "envio_gratis"
)

// Límites de una campaña.
const (
	// ApprovalTTL es lo que dura una propuesta sin aprobar.
	ApprovalTTL = 48 * time.Hour
	// MaxVersions: A y B.
	MaxVersions = 2
	// MaxProducts por versión.
	MaxProducts = 4
	// MaxRecipients por campaña (el plan gratis de Resend da 3.000 por mes).
	MaxRecipients = 3000
	// MaxSkipDates son los días sin envío que se pueden marcar.
	MaxSkipDates = 30
	// MaxStartDays: la campaña arranca como mucho en estos días.
	MaxStartDays = 60
	// MinHour y MaxHour son las horas de envío permitidas (Argentina).
	MinHour, MaxHour = 6, 22
	// SalesWindowDays: una compra cuenta para la versión hasta estos días
	// después del mail (elegido por Franco el 17/12).
	SalesWindowDays = 7
	// RecentlyMailedDays: quien recibió otra campaña hace menos que esto no
	// entra en una nueva.
	RecentlyMailedDays = 7
	// MaxCouponDays es lo más que dura un cupón después del último envío.
	MaxCouponDays = 30
	// NamePlaceholder se cambia por el primer nombre de cada persona.
	NamePlaceholder = "{nombre}"
)

// Errores de la campaña. Los mensajes los lee Duet o Franco.
var (
	ErrInvalid         = errors.New("campaña de mail inválida")
	ErrNotPending      = errors.New("la campaña ya no está pendiente de aprobación")
	ErrApprovalExpired = errors.New("la propuesta venció: pedile a Duet una nueva")
	ErrNotSending      = errors.New("la campaña no se está mandando: no hay nada que frenar")
	ErrNoRecipients    = errors.New("el grupo quedó vacío: nadie para mandarle (sin permiso, dados de baja o con otra campaña reciente)")
	ErrOutOfStock      = errors.New("un producto de la campaña no tiene stock")
)

// Offer es el cupón de una versión: un solo código para toda la mitad
// (elegido por Franco el 17/12), que se crea en Tiendanube al aprobar.
type Offer struct {
	Kind     OfferKind
	Percent  int    // sólo descuento
	Code     string // ej. VERANO10A
	CouponID int64  // id en Tiendanube, desde que se aprueba
}

// Version es una de las dos mitades.
type Version struct {
	Label      string // "A" o "B"
	Subject    string
	Body       string
	ProductIDs []int64
	Offer      Offer
	SendHour   int // hora de Argentina desde la que sale cada día
	// ImageKey es la imagen principal, de uploads/ en el bucket; ImageAlt
	// la describe para quien no ve imágenes. Las dos o ninguna.
	ImageKey string
	ImageAlt string
}

// Segment es el grupo de clientes, sobre la copia de Tiendanube. Sólo
// entran los que aceptan novedades y no se dieron de baja.
type Segment struct {
	MinOrders        *int
	MaxOrders        *int
	BoughtWithinDays *int
	NotBoughtInDays  *int
	// MostRecent: si es mayor que cero, sólo los que compraron más
	// recientemente, hasta esa cantidad.
	MostRecent int
}

// Campaign es un mail de campaña con sus versiones y su calendario.
type Campaign struct {
	ID              int64
	Name            string
	Variable        Variable
	Versions        []Version
	Segment         Segment
	StartDate       time.Time   // día de Argentina, a las 00:00
	SkipDates       []time.Time // días sin envío, a las 00:00
	DailyLimit      int         // mails por día entre las dos mitades
	ButtonText      string
	ButtonURL       string
	CouponValidDays int        // días que dura el cupón después del último envío
	CouponEnd       *time.Time // último día del cupón, desde que se aprueba
	Status          Status
	Detail          string
	CreatedAt       time.Time
	ApprovedBy      string
	ApprovedAt      *time.Time
	StoppedBy       string
	StoppedAt       *time.Time
	Recipients      int // desde que se aprueba
}

// Expired dice si la propuesta venció sin aprobarse.
func (c Campaign) Expired(now time.Time) bool {
	return c.Status == StatusPending && now.Sub(c.CreatedAt) >= ApprovalTTL
}

// HasOffer dice si alguna versión lleva cupón.
func (c Campaign) HasOffer() bool {
	for _, v := range c.Versions {
		if v.Offer.Kind != OfferNone {
			return true
		}
	}
	return false
}

// Version busca una versión por su letra.
func (c Campaign) Version(label string) (Version, bool) {
	for _, v := range c.Versions {
		if v.Label == label {
			return v, true
		}
	}
	return Version{}, false
}

// Approved devuelve la campaña aprobada, con sus cupones y su grupo.
func (c Campaign) Approved(identity string, at time.Time, versions []Version, couponEnd *time.Time, recipients int) Campaign {
	c.Status, c.ApprovedBy, c.ApprovedAt = StatusSending, identity, &at
	c.Versions = append([]Version(nil), versions...)
	c.CouponEnd, c.Recipients = couponEnd, recipients
	return c
}

// Stopped devuelve la campaña frenada por identity, con el motivo.
func (c Campaign) Stopped(identity, reason string, at time.Time) Campaign {
	c.Status, c.StoppedBy, c.StoppedAt, c.Detail = StatusStopped, identity, &at, reason
	return c
}

// Coupon es el cupón compartido de una mitad: sin límite de usos, vale del
// primer día de envío hasta End y no se suma a otros descuentos.
type Coupon struct {
	Code    string
	Kind    OfferKind
	Percent int
	Start   time.Time
	End     time.Time
}

// CouponFor arma el cupón de la versión v, del inicio de la campaña a end.
func (c Campaign) CouponFor(v Version, end time.Time) Coupon {
	return Coupon{Code: v.Offer.Code, Kind: v.Offer.Kind, Percent: v.Offer.Percent, Start: c.StartDate, End: end}
}

// Describe es el grupo en palabras, para la página de aprobación.
func (s Segment) Describe() string {
	parts := []string{"clientes que aceptaron recibir novedades"}
	switch {
	case s.MinOrders != nil && s.MaxOrders != nil && *s.MinOrders == *s.MaxOrders:
		parts = append(parts, fmt.Sprintf("con %d compras", *s.MinOrders))
	case s.MinOrders != nil && s.MaxOrders != nil:
		parts = append(parts, fmt.Sprintf("con %d a %d compras", *s.MinOrders, *s.MaxOrders))
	case s.MinOrders != nil:
		parts = append(parts, fmt.Sprintf("con %d compras o más", *s.MinOrders))
	case s.MaxOrders != nil:
		parts = append(parts, fmt.Sprintf("con %d compras o menos", *s.MaxOrders))
	}
	if s.BoughtWithinDays != nil {
		parts = append(parts, fmt.Sprintf("que compraron en los últimos %d días", *s.BoughtWithinDays))
	}
	if s.NotBoughtInDays != nil {
		parts = append(parts, fmt.Sprintf("que no compran hace más de %d días", *s.NotBoughtInDays))
	}
	if s.MostRecent > 0 {
		parts = append(parts, fmt.Sprintf("sólo los %d que compraron más recientemente", s.MostRecent))
	}
	return strings.Join(parts, ", ")
}
