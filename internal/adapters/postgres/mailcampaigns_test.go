package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/customer"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
	"github.com/mashats/meta-ads-manager/internal/domain/mailevent"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

func days(n int) *int { return &n }

func newMailCampaign(t *testing.T, s *Store) mailcampaign.Campaign {
	t.Helper()
	c := mailcampaign.Campaign{
		Name: "Semana 1", Variable: mailcampaign.VarOffer, Segment: mailcampaign.Segment{BoughtWithinDays: days(365), MostRecent: 10},
		Versions: []mailcampaign.Version{
			{Label: "A", Subject: "Verano", Body: "Hola", ProductIDs: []int64{7}, SendHour: 10},
			{Label: "B", Subject: "Verano", Body: "Hola", ProductIDs: []int64{7}, SendHour: 10,
				Offer: mailcampaign.Offer{Kind: mailcampaign.OfferFreeShipping, Code: "ENVIOB"}},
		},
		StartDate: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), SkipDates: []time.Time{time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)},
		DailyLimit: 70, ButtonText: "Ver", ButtonURL: "https://www.mashats.com.ar/", CouponValidDays: 3,
		Status: mailcampaign.StatusPending, CreatedAt: custNow,
	}
	created, err := s.CreateMailCampaign(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func TestMailCampaigns_CreateAndRead(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	c := newMailCampaign(t, s)
	got, err := s.GetMailCampaign(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != c.Name || got.Variable != mailcampaign.VarOffer || len(got.Versions) != 2 ||
		got.Versions[1].Offer.Code != "ENVIOB" || got.Versions[0].ProductIDs[0] != 7 || got.Segment.MostRecent != 10 ||
		*got.Segment.BoughtWithinDays != 365 || got.StartDate.Day() != 21 || got.SkipDates[0].Day() != 25 || got.CouponValidDays != 3 {
		t.Fatalf("no volvió igual: %+v", got)
	}
	if _, err := s.GetMailCampaign(ctx, 999); err == nil {
		t.Fatal("una campaña que no existe tiene que dar error")
	}
	list, err := s.ListMailCampaigns(ctx, 5)
	if err != nil || len(list) != 1 {
		t.Fatalf("lista %v %v", list, err)
	}
}

func TestMailCampaigns_AudienceFilters(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	records := []customer.Record{
		custRecord(1, 1, 100, 10, true),  // reciente, entra
		custRecord(2, 2, 100, 5, true),   // el más reciente, entra
		custRecord(3, 1, 100, 20, false), // no acepta novedades
		custRecord(4, 1, 100, 400, true), // compró hace más de un año
		custRecord(5, 1, 100, 30, true),  // se dio de baja
	}
	if err := s.ReplaceCustomers(ctx, records, custNow); err != nil {
		t.Fatal(err)
	}
	if err := s.Unsubscribe(ctx, "c5@x.com", custNow); err != nil {
		t.Fatal(err)
	}
	got, err := s.CampaignAudience(ctx, mailcampaign.Segment{BoughtWithinDays: days(365)}, custNow.AddDate(0, 0, -7), custNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].CustomerID != 2 || got[1].CustomerID != 1 || got[0].FirstName != "Ana2" || got[0].Email != "c2@x.com" {
		t.Fatalf("grupo %+v", got)
	}
	one, _ := s.CampaignAudience(ctx, mailcampaign.Segment{BoughtWithinDays: days(365), MostRecent: 1}, custNow.AddDate(0, 0, -7), custNow)
	if len(one) != 1 || one[0].CustomerID != 2 {
		t.Fatalf("most_recent %+v", one)
	}

	// Quien quedó en otra campaña que sigue saliendo no entra.
	c := newMailCampaign(t, s)
	c.ApprovedBy, c.ApprovedAt = "franco", &custNow
	if err := s.StartMailCampaign(ctx, c, mailcampaign.Split(got[:1], []string{"A"}, []int{0})); err != nil {
		t.Fatal(err)
	}
	again, _ := s.CampaignAudience(ctx, mailcampaign.Segment{BoughtWithinDays: days(365)}, custNow.AddDate(0, 0, -7), custNow)
	if len(again) != 1 || again[0].CustomerID != 1 {
		t.Fatalf("la persona en otra campaña volvió a entrar: %+v", again)
	}
}

func startedCampaign(t *testing.T, s *Store, n int) mailcampaign.Campaign {
	t.Helper()
	ctx := context.Background()
	records := make([]customer.Record, n)
	rs := make([]mailcampaign.Recipient, n)
	perm := make([]int, n)
	for i := range n {
		records[i] = custRecord(int64(i+1), 1, 100, i+1, true)
		rs[i] = mailcampaign.Recipient{CustomerID: int64(i + 1), Email: records[i].Email, FirstName: "Ana"}
		perm[i] = i
	}
	if err := s.ReplaceCustomers(ctx, records, custNow); err != nil {
		t.Fatal(err)
	}
	c := newMailCampaign(t, s)
	end := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	c = c.Approved("franco", custNow, c.Versions, &end, n)
	if err := s.StartMailCampaign(ctx, c, mailcampaign.Split(rs, []string{"A", "B"}, perm)); err != nil {
		t.Fatal(err)
	}
	if err := s.StartMailCampaign(ctx, c, nil); !errors.Is(err, registry.ErrConflict) {
		t.Fatalf("aprobar dos veces: %v", err)
	}
	return c
}

func TestMailCampaigns_ClaimSendAndFinish(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	c := startedCampaign(t, s, 4)
	got, _ := s.GetMailCampaign(ctx, c.ID)
	if got.Status != mailcampaign.StatusSending || got.Recipients != 4 || got.CouponEnd == nil || got.CouponEnd.Day() != 30 {
		t.Fatalf("campaña aprobada %+v", got)
	}
	if sending, _ := s.SendingMailCampaigns(ctx); len(sending) != 1 {
		t.Fatalf("saliendo %d", len(sending))
	}
	claimed, err := claimUpTo(s, c.ID, "A", 5, custNow)
	if err != nil || len(claimed) != 2 || claimed[0].Version != "A" || claimed[0].Status != mailcampaign.RecipientSending {
		t.Fatalf("tomados %+v %v", claimed, err)
	}
	if n := quotaUsed(t, s, mailquota.KindCampaign, custNow); n != 2 {
		t.Fatalf("intentos %d", n)
	}
	if n, _ := s.CountVersionAttemptsSince(ctx, c.ID, "B", custNow); n != 0 {
		t.Fatalf("intentos B %d", n)
	}
	sent := claimed[0].WithStatus(mailcampaign.RecipientSent, "")
	sent.SentAt, sent.ProviderID = &custNow, "re_1"
	if err := s.UpdateCampaignRecipient(ctx, sent); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateCampaignRecipient(ctx, sent); !errors.Is(err, registry.ErrConflict) {
		t.Fatalf("guardar dos veces: %v", err)
	}
	if err := s.ReleaseCampaignRecipient(ctx, claimed[1].ID); err != nil {
		t.Fatal(err)
	}
	if to, ok, err := s.RecipientOf(ctx, "re_1"); err != nil || !ok || to != "c1@x.com" && to != claimed[0].Email {
		t.Fatalf("RecipientOf %q %v %v", to, ok, err)
	}
	if done, _ := s.FinishMailCampaign(ctx, c.ID); done {
		t.Fatal("terminó con gente esperando")
	}
	// Un "sending" viejo queda en duda.
	stuck, _ := claimUpTo(s, c.ID, "B", 1, custNow.Add(-time.Hour))
	if n, err := s.MarkStuckCampaignRecipients(ctx, custNow.Add(-30*time.Minute)); err != nil || n != 1 {
		t.Fatalf("colgados %d %v", n, err)
	}
	if r, _ := s.GetCampaignRecipient(ctx, stuck[0].ID); r.Status != mailcampaign.RecipientUncertain {
		t.Fatalf("estado %s", r.Status)
	}
	if sentList, _ := s.CampaignSent(ctx, c.ID); len(sentList) != 2 {
		t.Fatalf("enviados %d", len(sentList))
	}

	stopped := got.Stopped("franco", "lo frenó Franco", custNow)
	if err := s.StopMailCampaign(ctx, stopped); err != nil {
		t.Fatal(err)
	}
	if err := s.StopMailCampaign(ctx, stopped); !errors.Is(err, registry.ErrConflict) {
		t.Fatalf("frenar dos veces: %v", err)
	}
	if more, _ := claimUpTo(s, c.ID, "B", 5, custNow); len(more) != 0 {
		t.Fatal("se tomaron personas de una campaña frenada")
	}
	stats, err := s.CampaignStats(ctx, c.ID)
	if err != nil || len(stats) != 2 {
		t.Fatalf("stats %+v %v", stats, err)
	}
	if stats[0].Label != "A" || stats[0].Sent != 1 || stats[0].Skipped != 1 || stats[1].Sent != 1 || stats[1].Skipped != 1 {
		t.Fatalf("stats %+v", stats)
	}
}

func TestMailCampaigns_StatsHealthAndRedaction(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	c := startedCampaign(t, s, 2)
	claimed, _ := claimUpTo(s, c.ID, "A", 1, custNow)
	r := claimed[0].WithStatus(mailcampaign.RecipientSent, "")
	r.SentAt, r.ProviderID = &custNow, "re_a"
	if err := s.UpdateCampaignRecipient(ctx, r); err != nil {
		t.Fatal(err)
	}
	for i, k := range []mailevent.Kind{mailevent.Delivered, mailevent.Opened, mailevent.Clicked, mailevent.Clicked, mailevent.Complained} {
		e := mailevent.Event{ID: "ev" + string(rune('0'+i)), EmailID: "re_a", Kind: k, At: custNow.Add(time.Minute)}
		if _, err := s.SaveMailEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Unsubscribe(ctx, r.Email, custNow.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	stats, _ := s.CampaignStats(ctx, c.ID)
	a := stats[0]
	if a.Delivered != 1 || a.Opened != 1 || a.Clicked != 1 || a.Complained != 1 || a.Unsubscribed != 1 || stats[1].Pending != 1 {
		t.Fatalf("stats %+v", stats)
	}
	if h, _ := s.CampaignHealth(ctx, c.ID); h.Sent != 1 || h.Complained != 1 || h.Bounced != 0 {
		t.Fatalf("salud %+v", h)
	}
	res, err := s.MailResults(ctx, custNow.Add(-time.Hour), mailevent.KindCampaign, 10)
	if err != nil || len(res) != 1 {
		t.Fatalf("resultados %+v %v", res, err)
	}
	if got := res[0]; got.Kind != mailevent.KindCampaign || got.CampaignID != c.ID || got.Version != "A" || got.Subject != "Verano" ||
		got.Clicks != 2 || got.Opens != 1 || got.ComplainedAt.IsZero() || got.CouponCode != "" {
		t.Fatalf("resultado de campaña %+v", got)
	}
	if cart, _ := s.MailResults(ctx, custNow.Add(-time.Hour), mailevent.KindCart, 10); len(cart) != 0 {
		t.Fatalf("el filtro de carrito trajo campañas: %+v", cart)
	}

	// El pedido de borrado de la persona B deja su mail sin salir.
	if err := s.RedactCustomer(ctx, customer.Redaction{CustomerID: 2, Email: "c2@x.com"}, custNow); err != nil {
		t.Fatal(err)
	}
	if left, _ := claimUpTo(s, c.ID, "B", 5, custNow); len(left) != 0 {
		t.Fatal("salió un mail a alguien que pidió borrar sus datos")
	}
	if err := s.RedactStore(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetCampaignRecipient(ctx, r.ID); got.Email != "" || got.FirstName != "" {
		t.Fatalf("quedaron datos: %+v", got)
	}
}

// claimUpTo toma hasta n personas de la mitad, sin cupo ni tope que molesten.
func claimUpTo(s *Store, id int64, label string, n int, at time.Time) ([]mailcampaign.Recipient, error) {
	var out []mailcampaign.Recipient
	for range n {
		r, ok, err := s.ClaimCampaignRecipient(context.Background(), mailcampaign.Claim{CampaignID: id, Label: label, At: at,
			VersionQuota: 1000, Gate: quotaGate(mailquota.KindCampaign, 1, at)})
		if err != nil || !ok {
			return out, err
		}
		out = append(out, r)
	}
	return out, nil
}

func TestMailCampaigns_ClaimRespectsQuotaAndCap(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	c := startedCampaign(t, s, 6)
	setQuota(t, s, roomyQuota().WithLimit(mailquota.KindCampaign, mailquota.Limit{Cap: 3}))
	claim := func(label string, quota, _ int) bool {
		_, ok, err := s.ClaimCampaignRecipient(ctx, mailcampaign.Claim{CampaignID: c.ID, Label: label, At: custNow,
			VersionQuota: quota, Gate: quotaGate(mailquota.KindCampaign, 1, custNow)})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !claim("A", 2, 3) || !claim("A", 2, 3) || claim("A", 2, 3) {
		t.Fatal("el cupo de la mitad A es 2")
	}
	if !claim("B", 2, 3) || claim("B", 2, 3) {
		t.Fatal("el cupo de campañas es 3 entre las dos mitades")
	}
	// Un rechazado cuenta en el cupo: si no, un error de Resend vaciaría el grupo en una pasada.
	got, _ := s.GetCampaignRecipient(ctx, 1)
	if err := s.UpdateCampaignRecipient(ctx, got.WithStatus(mailcampaign.RecipientFailed, "rechazado")); err != nil {
		t.Fatal(err)
	}
	if n := quotaUsed(t, s, mailquota.KindCampaign, custNow); n != 3 {
		t.Fatalf("intentos %d", n)
	}
}
