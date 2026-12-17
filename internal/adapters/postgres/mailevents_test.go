package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/mailevent"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

func TestMailEvents_SavedOnceAndSummedPerMail(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	at := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

	e, err := s.CreateRecoveryEmail(ctx, pendingEmail(11, at))
	if err != nil {
		t.Fatal(err)
	}
	sent := e.WithStatus(recovery.StatusSent, "")
	sent.AttemptedAt, sent.SentAt, sent.ProviderID = &at, &at, "re_1"
	if err := s.UpdateRecoveryEmail(ctx, sent, recovery.StatusPending); err != nil {
		t.Fatal(err)
	}

	events := []mailevent.Event{
		{ID: "a", EmailID: "re_1", Kind: mailevent.Delivered, At: at.Add(time.Minute)},
		{ID: "b", EmailID: "re_1", Kind: mailevent.Opened, At: at.Add(time.Hour)},
		{ID: "c", EmailID: "re_1", Kind: mailevent.Opened, At: at.Add(2 * time.Hour)},
		{ID: "d", EmailID: "re_1", Kind: mailevent.Clicked, At: at.Add(3 * time.Hour), Link: "https://tienda/c"},
		{ID: "z", EmailID: "re_otro", Kind: mailevent.Opened, At: at},
	}
	for _, ev := range events {
		if ok, err := s.SaveMailEvent(ctx, ev); err != nil || !ok {
			t.Fatalf("guardar %s: %v %v", ev.ID, ok, err)
		}
	}
	if ok, err := s.SaveMailEvent(ctx, events[1]); err != nil || ok {
		t.Fatalf("el reintento se guardó dos veces: %v %v", ok, err)
	}

	if to, ok, err := s.RecipientOf(ctx, "re_1"); err != nil || !ok || to != "ana@example.com" {
		t.Fatalf("destinatario = %q %v %v", to, ok, err)
	}
	if _, ok, err := s.RecipientOf(ctx, "re_ajeno"); err != nil || ok {
		t.Fatalf("mail ajeno = %v %v", ok, err)
	}

	got, err := s.MailResults(ctx, at.Add(-time.Hour), mailevent.KindAll, 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("resultados = %+v, %v", got, err)
	}
	r := got[0]
	if r.MailID != e.ID || r.CheckoutID != 11 || !r.SentAt.Equal(at) || !r.DeliveredAt.Equal(at.Add(time.Minute)) ||
		r.Opens != 2 || !r.FirstOpenAt.Equal(at.Add(time.Hour)) || r.Clicks != 1 || !r.FirstClickAt.Equal(at.Add(3*time.Hour)) ||
		!r.BouncedAt.IsZero() || !r.ComplainedAt.IsZero() {
		t.Fatalf("resultado = %+v", r)
	}

	if got, _ := s.MailResults(ctx, at.Add(time.Hour), mailevent.KindAll, 10); len(got) != 0 {
		t.Fatalf("since posterior al envío: %+v", got)
	}
}
