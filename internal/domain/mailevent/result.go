package mailevent

import (
	"fmt"
	"time"
)

// MailKind es de qué mail se trata.
type MailKind string

const (
	// KindAll no filtra.
	KindAll MailKind = ""
	// KindCart es el mail de recuperación de carrito.
	KindCart MailKind = "carrito"
	// KindPurchase es el mail post compra.
	KindPurchase MailKind = "post_compra"
	// KindCampaign es el mail de campaña (mitad A o B).
	KindCampaign MailKind = "campana"
)

// ParseMailKind valida el filtro; "" es todos.
func ParseMailKind(s string) (MailKind, error) {
	switch k := MailKind(s); k {
	case KindAll, KindCart, KindPurchase, KindCampaign:
		return k, nil
	default:
		return "", fmt.Errorf("kind va vacío o es %s, %s o %s", KindCart, KindPurchase, KindCampaign)
	}
}

// Result es lo que pasó con un mail que salió: se arma con los avisos de
// Resend guardados. Una fecha en cero es que no pasó.
type Result struct {
	Kind         MailKind
	MailID       int64 // id del mail en su tabla (recovery_email_id si es de carrito)
	CheckoutID   int64 // carrito
	OrderNumber  int64 // post compra
	CampaignID   int64 // campaña
	Version      string
	Subject      string // en la campaña, el de la versión, sin el nombre puesto
	CouponCode   string
	SentAt       time.Time
	DeliveredAt  time.Time
	FirstOpenAt  time.Time
	Opens        int
	FirstClickAt time.Time
	Clicks       int
	BouncedAt    time.Time
	BounceType   string
	ComplainedAt time.Time
}
