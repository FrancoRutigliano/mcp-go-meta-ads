package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

func TestPurchaseTemplates_OneActiveAtATime(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	at := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

	if _, ok, err := s.ActivePurchaseTemplate(ctx); err != nil || ok {
		t.Fatalf("sin plantillas: %v %v", ok, err)
	}
	first := mustTemplate(t, s, "Gracias", at)
	second := mustTemplate(t, s, "Gracias 2", at)

	if err := s.ActivatePurchaseTemplate(ctx, first.Approved("franco", at)); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivatePurchaseTemplate(ctx, first.Approved("franco", at)); !errors.Is(err, registry.ErrConflict) {
		t.Fatalf("activar dos veces: %v", err)
	}
	if err := s.ActivatePurchaseTemplate(ctx, second.Approved("franco", at.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	active, ok, err := s.ActivePurchaseTemplate(ctx)
	if err != nil || !ok || active.ID != second.ID || active.ApprovedBy != "franco" || !active.ApprovedAt.Equal(at.Add(time.Hour)) {
		t.Fatalf("activa = %+v %v %v", active, ok, err)
	}
	if old, err := s.GetPurchaseTemplate(ctx, first.ID); err != nil || old.Status != purchasemail.TemplateReplaced {
		t.Fatalf("la primera = %+v %v", old, err)
	}

	if err := s.StopPurchaseTemplate(ctx, first.Stopped("franco", at)); !errors.Is(err, registry.ErrConflict) {
		t.Fatalf("apagar una reemplazada: %v", err)
	}
	if err := s.StopPurchaseTemplate(ctx, active.Stopped("franco", at.Add(2*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.ActivePurchaseTemplate(ctx); ok {
		t.Fatal("sigue activa después de apagarla")
	}
	if _, err := s.GetPurchaseTemplate(ctx, 9999); domain.KindOf(err) != domain.KindNotFound {
		t.Fatalf("plantilla inexistente: %v", err)
	}
}

func TestPurchaseMails_OncePerOrder(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	at := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	tpl := mustTemplate(t, s, "Gracias", at)
	// Con la plantilla pendiente (o apagada) no se toma ningún pedido.
	if _, ok, err := s.ClaimPurchaseMail(ctx, purchasemail.Mail{OrderID: 499, TemplateID: tpl.ID,
		Status: purchasemail.StatusSending, CreatedAt: at}, quotaGate(mailquota.KindPurchase, 1, at)); err != nil || ok {
		t.Fatalf("plantilla pendiente: %v %v", ok, err)
	}
	if err := s.ActivatePurchaseTemplate(ctx, tpl.Approved("franco", at)); err != nil {
		t.Fatal(err)
	}

	m := purchasemail.Mail{OrderID: 500, OrderNumber: 1200, TemplateID: tpl.ID, To: "maria@mail.com", ContactName: "María",
		Total: 5_000_050, Items: []recovery.Item{{Name: "Boina", Quantity: 1, Price: domain.Money{Cents: 5_000_050}}},
		Status: purchasemail.StatusSending, CreatedAt: at}
	claimed, ok, err := s.ClaimPurchaseMail(ctx, m, quotaGate(mailquota.KindPurchase, 1, at))
	if err != nil || !ok || claimed.ID == 0 {
		t.Fatalf("tomar: %+v %v %v", claimed, ok, err)
	}
	if _, ok, err := s.ClaimPurchaseMail(ctx, m, quotaGate(mailquota.KindPurchase, 1, at)); err != nil || ok {
		t.Fatalf("el mismo pedido dos veces: %v %v", ok, err)
	}
	if n := quotaUsed(t, s, mailquota.KindPurchase, at); n != 1 {
		t.Fatalf("intentos = %d", n)
	}

	sent := claimed.WithStatus(purchasemail.StatusSent, "")
	sent.SentAt, sent.ProviderID, sent.CouponID, sent.CouponCode = &at, "re_p1", 77, "MARIA10"
	if err := s.UpdatePurchaseMail(ctx, sent, purchasemail.StatusSending); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdatePurchaseMail(ctx, sent, purchasemail.StatusSending); !errors.Is(err, registry.ErrConflict) {
		t.Fatalf("actualizar desde un estado viejo: %v", err)
	}
	got, err := s.GetPurchaseMail(ctx, claimed.ID)
	if err != nil || got.Status != purchasemail.StatusSent || got.CouponCode != "MARIA10" || got.Total != 5_000_050 ||
		len(got.Items) != 1 || got.Items[0].Name != "Boina" || got.OrderNumber != 1200 {
		t.Fatalf("leído = %+v %v", got, err)
	}
	if to, ok, err := s.RecipientOf(ctx, "re_p1"); err != nil || !ok || to != "maria@mail.com" {
		t.Fatalf("destinatario por id de Resend = %q %v %v", to, ok, err)
	}

	// Liberar: sólo un mail que sigue en sending vuelve a la fila.
	again := purchasemail.Mail{OrderID: 502, TemplateID: tpl.ID, To: "x@mail.com", Status: purchasemail.StatusSending, CreatedAt: at}
	held, ok, err := s.ClaimPurchaseMail(ctx, again, quotaGate(mailquota.KindPurchase, 1, at))
	if err != nil || !ok {
		t.Fatal(err)
	}
	if err := s.ReleasePurchaseMail(ctx, held.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.ClaimPurchaseMail(ctx, again, quotaGate(mailquota.KindPurchase, 1, at)); err != nil || !ok {
		t.Fatalf("después de liberar se tenía que poder tomar: %v %v", ok, err)
	}
	if err := s.ReleasePurchaseMail(ctx, claimed.ID); !errors.Is(err, registry.ErrConflict) {
		t.Fatalf("liberar uno enviado: %v", err)
	}

	skipped := purchasemail.Mail{OrderID: 501, TemplateID: tpl.ID, Status: purchasemail.StatusSkipped, CreatedAt: at.Add(time.Minute)}
	if _, ok, err := s.ClaimPurchaseMail(ctx, skipped, quotaGate(mailquota.KindPurchase, 1, at)); err != nil || !ok {
		t.Fatalf("omitido: %v %v", ok, err)
	}
	// Cuentan el enviado y el que está saliendo; el omitido no.
	if n := quotaUsed(t, s, mailquota.KindPurchase, at); n != 2 {
		t.Fatalf("los omitidos no cuentan para el tope: %d", n)
	}
	recent, err := s.RecentPurchaseMails(ctx, 10)
	if err != nil || len(recent) != 3 || recent[0].OrderID != 501 {
		t.Fatalf("recientes = %+v %v", recent, err)
	}
}

func mustTemplate(t *testing.T, s *Store, subject string, at time.Time) purchasemail.Template {
	t.Helper()
	tpl, err := purchasemail.NewTemplate(subject, "Cuerpo", at)
	if err != nil {
		t.Fatal(err)
	}
	if tpl, err = s.CreatePurchaseTemplate(context.Background(), tpl); err != nil {
		t.Fatal(err)
	}
	return tpl
}
