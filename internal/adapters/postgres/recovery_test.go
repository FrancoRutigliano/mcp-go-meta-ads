package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

func pendingEmail(checkoutID int64, at time.Time) recovery.Email {
	return recovery.Email{CheckoutID: checkoutID, To: "ana@example.com", ContactName: "Ana", Subject: "Tu carrito",
		Body: "Hola", CouponPercent: 10, CheckoutURL: "https://tienda/c",
		CheckoutSubtotal: 1690050, CheckoutShipping: 1300000, CheckoutTotal: 2990050,
		Items: []recovery.Item{{ProductID: 1, Name: "Aros Flor rojo", Variant: "Rojo", Quantity: 1,
			Price: domain.Money{Cents: 1690050}, ImageURL: "https://cdn/aros.jpg"}}, Status: recovery.StatusPending, CreatedAt: at}
}

func TestRecoveryEmail_RoundTripOnePerCheckoutAndConditionalUpdate(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	at := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	e, err := s.CreateRecoveryEmail(ctx, pendingEmail(7, at))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetRecoveryEmail(ctx, e.ID)
	if err != nil || got.CheckoutTotal != 2990050 || got.CheckoutSubtotal != 1690050 || got.CheckoutShipping != 1300000 ||
		got.Items[0] != pendingEmail(7, at).Items[0] || got.Status != recovery.StatusPending || got.CouponPercent != 10 || got.CouponID != 0 || got.CouponCode != "" {
		t.Fatalf("ida y vuelta = %+v, err = %v", got, err)
	}
	if _, err := s.CreateRecoveryEmail(ctx, pendingEmail(7, at)); !errors.Is(err, recovery.ErrAlreadyProposed) {
		t.Fatalf("segundo mail al mismo carrito: err = %v", err)
	}

	sending := got.WithStatus(recovery.StatusSending, "")
	sending.AttemptedAt = &at
	sending.CouponID, sending.CouponCode = 901, "ANA10"
	if err := s.UpdateRecoveryEmail(ctx, sending, recovery.StatusPending); err != nil {
		t.Fatal(err)
	}
	if saved, _ := s.GetRecoveryEmail(ctx, e.ID); saved.CouponID != 901 || saved.CouponCode != "ANA10" {
		t.Fatalf("cupón guardado = %d %q", saved.CouponID, saved.CouponCode)
	}
	if err := s.UpdateRecoveryEmail(ctx, sending, recovery.StatusPending); !errors.Is(err, registry.ErrConflict) {
		t.Fatalf("actualizar desde un estado viejo: err = %v", err)
	}
	if n := quotaUsed(t, s, mailquota.KindRecovery, at); n != 1 {
		t.Fatalf("intentos = %d", n)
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

func TestDecodeItems_ReadsRowsSavedBeforeMigration7(t *testing.T) {
	items, err := decodeItems([]byte(`["Aros Flor rojo","Boina"]`))
	if err != nil || len(items) != 2 || items[1].Name != "Boina" {
		t.Fatalf("nombres sueltos = %+v, err = %v", items, err)
	}
	if _, err := decodeItems([]byte(`{"x":1}`)); err == nil {
		t.Fatal("un objeto no es una lista de productos")
	}
	enc, err := encodeItems([]recovery.Item{{Name: "Boina", Quantity: 2, Price: domain.Money{Cents: 100}}})
	if err != nil {
		t.Fatal(err)
	}
	back, err := decodeItems([]byte(enc))
	if err != nil || back[0].Name != "Boina" || back[0].Quantity != 2 || back[0].Price.Cents != 100 {
		t.Fatalf("ida y vuelta = %+v, err = %v", back, err)
	}
}

func TestPendingRecoveryEmails_OldestFirstUpToTheCutoff(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	at := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	first, _ := s.CreateRecoveryEmail(ctx, pendingEmail(1, at))
	second, _ := s.CreateRecoveryEmail(ctx, pendingEmail(2, at.Add(time.Minute)))
	_, _ = s.CreateRecoveryEmail(ctx, pendingEmail(3, at.Add(time.Hour)))
	sent := pendingEmail(4, at)
	sent.Status = recovery.StatusSent
	_, _ = s.CreateRecoveryEmail(ctx, sent)

	got, err := s.PendingRecoveryEmails(ctx, at.Add(time.Minute+time.Second), 10)

	if err != nil || len(got) != 2 || got[0].ID != first.ID || got[1].ID != second.ID {
		t.Fatalf("pendientes = %+v, err = %v", got, err)
	}
	if got, _ := s.PendingRecoveryEmails(ctx, at.Add(time.Hour), 1); len(got) != 1 {
		t.Fatalf("no respeta el límite: %d", len(got))
	}
}
