package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

func pendingEmail(checkoutID int64, at time.Time) recovery.Email {
	return recovery.Email{CheckoutID: checkoutID, To: "ana@example.com", ContactName: "Ana", Subject: "Tu carrito",
		Body: "Hola", CouponID: 5, CheckoutURL: "https://tienda/c", CheckoutTotal: 2990050,
		Products: []string{"Aros Flor rojo"}, Status: recovery.StatusPending, CreatedAt: at}
}

func TestRecoveryEmail_RoundTripOnePerCheckoutAndConditionalUpdate(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	at := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	e, err := s.CreateRecoveryEmail(ctx, pendingEmail(7, at))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetRecoveryEmail(ctx, e.ID)
	if err != nil || got.CheckoutTotal != 2990050 || got.Products[0] != "Aros Flor rojo" || got.Status != recovery.StatusPending || got.CouponID != 5 {
		t.Fatalf("ida y vuelta = %+v, err = %v", got, err)
	}
	if _, err := s.CreateRecoveryEmail(ctx, pendingEmail(7, at)); !errors.Is(err, recovery.ErrAlreadyProposed) {
		t.Fatalf("segundo mail al mismo carrito: err = %v", err)
	}

	sending := got.WithStatus(recovery.StatusSending, "")
	sending.AttemptedAt = &at
	if err := s.UpdateRecoveryEmail(ctx, sending, recovery.StatusPending); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateRecoveryEmail(ctx, sending, recovery.StatusPending); !errors.Is(err, registry.ErrConflict) {
		t.Fatalf("actualizar desde un estado viejo: err = %v", err)
	}
	if n, err := s.CountRecoveryAttemptsSince(ctx, at); err != nil || n != 1 {
		t.Fatalf("intentos = %d, err = %v", n, err)
	}
	if blocking, ok, err := s.BlockingRecoveryEmail(ctx, 7); err != nil || !ok || blocking.ID != e.ID {
		t.Fatalf("bloqueante = %+v %v %v", blocking, ok, err)
	}

	failed := sending.WithStatus(recovery.StatusFailed, "rechazado")
	if err := s.UpdateRecoveryEmail(ctx, failed, recovery.StatusSending); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.BlockingRecoveryEmail(ctx, 7); ok {
		t.Fatal("un mail fallido no bloquea otro")
	}
	if _, err := s.CreateRecoveryEmail(ctx, pendingEmail(7, at)); err != nil {
		t.Fatalf("después de un fallo se puede proponer de nuevo: %v", err)
	}
}

func TestUnsubscribe_IsIdempotent(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	at := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	if ok, err := s.IsUnsubscribed(ctx, "ana@example.com"); err != nil || ok {
		t.Fatalf("antes de la baja: %v %v", ok, err)
	}
	for i := 0; i < 2; i++ {
		if err := s.Unsubscribe(ctx, "ana@example.com", at); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := s.IsUnsubscribed(ctx, "ana@example.com"); err != nil || !ok {
		t.Fatalf("después de la baja: %v %v", ok, err)
	}
}
