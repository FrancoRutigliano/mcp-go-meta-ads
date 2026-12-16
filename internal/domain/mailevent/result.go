package mailevent

import "time"

// Result es lo que pasó con un mail de recuperación que salió: se arma con
// los avisos de Resend guardados. Una fecha en cero es que no pasó.
type Result struct {
	RecoveryEmailID int64
	CheckoutID      int64
	Subject         string
	CouponCode      string
	SentAt          time.Time
	DeliveredAt     time.Time
	FirstOpenAt     time.Time
	Opens           int
	FirstClickAt    time.Time
	Clicks          int
	BouncedAt       time.Time
	BounceType      string
	ComplainedAt    time.Time
}
