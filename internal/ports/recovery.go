package ports

import (
	"context"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// CheckoutGateway son los carritos abandonados de Tiendanube.
type CheckoutGateway interface {
	ListAbandonedCheckouts(ctx context.Context, since time.Time) ([]recovery.Checkout, error)
	GetCheckout(ctx context.Context, id int64) (recovery.Checkout, error)
	AssignCoupon(ctx context.Context, checkoutID, couponID int64) error
}

// CouponGateway crea y borra los cupones de Tiendanube del mail de
// recuperación (DECISIONES.md #55).
type CouponGateway interface {
	// CreateCoupon devuelve el id del cupón. Si Tiendanube no aceptó el
	// código (por ejemplo, ya existe), el error es recovery.ErrCouponCodeRejected.
	CreateCoupon(ctx context.Context, c recovery.Coupon) (int64, error)
	DeleteCoupon(ctx context.Context, id int64) error
}

// OutgoingMail es un mail listo para salir.
type OutgoingMail struct {
	To             string
	Subject        string
	Text           string // versión sin diseño
	HTML           string // versión con diseño
	UnsubscribeURL string // va en List-Unsubscribe
	IdempotencyKey string // el mismo pedido no sale dos veces
}

// Mailer manda mails. Devuelve el id del proveedor. Si el error es
// recovery.ErrMailRejected el mail seguro no salió; cualquier otro error deja la duda.
type Mailer interface {
	Send(ctx context.Context, m OutgoingMail) (string, error)
}

// RecoveryStore guarda los mails de recuperación y las bajas.
type RecoveryStore interface {
	// CreateRecoveryEmail guarda la propuesta. recovery.ErrAlreadyProposed
	// si el carrito ya tiene un mail que bloquea otro.
	CreateRecoveryEmail(ctx context.Context, e recovery.Email) (recovery.Email, error)
	GetRecoveryEmail(ctx context.Context, id int64) (recovery.Email, error)
	// BlockingRecoveryEmail devuelve el mail del carrito que impide otro.
	BlockingRecoveryEmail(ctx context.Context, checkoutID int64) (recovery.Email, bool, error)
	// UpdateRecoveryEmail guarda e sólo si sigue en el estado from;
	// registry.ErrConflict si cambió.
	UpdateRecoveryEmail(ctx context.Context, e recovery.Email, from recovery.Status) error
	// ClaimRecoveryEmail pasa e de pendiente a "sending" si hay lugar en el
	// cupo de mails de carrito (g): mailquota.ErrNoRoom si no lo hay,
	// registry.ErrConflict si ya no estaba pendiente.
	ClaimRecoveryEmail(ctx context.Context, e recovery.Email, g mailquota.Gate) error
	// PendingRecoveryEmails son los mails pendientes creados antes de until,
	// del más viejo al más nuevo, como mucho limit (aprobación por lote).
	PendingRecoveryEmails(ctx context.Context, until time.Time, limit int) ([]recovery.Email, error)
	IsUnsubscribed(ctx context.Context, address string) (bool, error)
	Unsubscribe(ctx context.Context, address string, at time.Time) error
}
