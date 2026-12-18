package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// roomyQuota son cupos de sobra para los tests que no prueban cupos.
func roomyQuota() mailquota.Settings {
	return mailquota.Defaults(mailquota.InitialCaps{Recovery: 1000, Purchase: 1000, Campaign: 1000})
}

func setQuota(t *testing.T, s *Store, st mailquota.Settings) {
	t.Helper()
	st.SetBy, st.SetAt = "test", custNow
	if err := st.Validate(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveMailQuotaSettings(context.Background(), st); err != nil {
		t.Fatal(err)
	}
}

func quotaGate(k mailquota.Kind, mails int, at time.Time) mailquota.Gate {
	return mailquota.Gate{Kind: k, Mails: mails, Window: mailquota.WindowAt(at, time.UTC)}
}

func quotaUsed(t *testing.T, s *Store, k mailquota.Kind, at time.Time) int {
	t.Helper()
	u, err := s.MailQuotaUsage(context.Background(), mailquota.WindowAt(at, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return u.Day[k]
}

func TestMailQuota_SeedOnlyOnceAndLatestWins(t *testing.T) {
	s, ctx := migratedStoreNoQuota(t), context.Background()
	if _, found, err := s.MailQuotaSettings(ctx); err != nil || found {
		t.Fatalf("recién migrada no hay cupos: %v %v", found, err)
	}
	first := mailquota.Defaults(mailquota.InitialCaps{Recovery: 100, Purchase: 30, Campaign: 90})
	first.SetAt = custNow
	got, err := s.SeedMailQuotaSettings(ctx, first)
	if err != nil || got.DailyTotal != 240 || got.Limits[mailquota.KindRecovery] != (mailquota.Limit{Reserve: 100, Cap: 100}) {
		t.Fatalf("primera configuración: %+v %v", got, err)
	}
	// Un segundo arranque, con otras variables, no pisa nada.
	again, err := s.SeedMailQuotaSettings(ctx, roomyQuota())
	if err != nil || again.DailyTotal != 240 {
		t.Fatalf("el arranque pisó los cupos: %+v %v", again, err)
	}
	weekend := first.WithLimit(mailquota.KindCampaign, mailquota.Limit{Cap: 1500})
	weekend.DailyTotal, weekend.PlanMonthly, weekend.SetBy = 1700, 50000, "franco"
	if _, err := s.SaveMailQuotaSettings(ctx, weekend); err != nil {
		t.Fatal(err)
	}
	latest, found, err := s.MailQuotaSettings(ctx)
	if err != nil || !found || latest.DailyTotal != 1700 || latest.PlanMonthly != 50000 || latest.SetBy != "franco" ||
		latest.Limits[mailquota.KindCampaign].Cap != 1500 || !latest.SetAt.Equal(custNow) {
		t.Fatalf("vale la última: %+v %v", latest, err)
	}
}

func TestMailQuota_UsageCountsEveryKindByDayAndMonth(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	c := startedCampaign(t, s, 4)
	yesterday := custNow.AddDate(0, 0, -1)
	if _, err := claimUpTo(s, c.ID, "A", 1, yesterday); err != nil {
		t.Fatal(err)
	}
	if _, err := claimUpTo(s, c.ID, "B", 2, custNow); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.ReserveCampaignTest(ctx, mailcampaign.TestMail{CampaignID: c.ID, Fingerprint: "f", Mails: 3,
		Status: mailcampaign.TestSending, CreatedAt: custNow}, quotaGate(mailquota.KindTest, 3, custNow)); err != nil || !ok {
		t.Fatalf("prueba: %v %v", ok, err)
	}
	u, err := s.MailQuotaUsage(ctx, mailquota.WindowAt(custNow, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if u.Day[mailquota.KindCampaign] != 2 || u.Day[mailquota.KindTest] != 3 || u.Month != 6 {
		t.Fatalf("uso = %+v (ayer cuenta en el mes y no en el día)", u)
	}
}

// El caso que pidió Franco: una campaña grande no deja sin lugar a los carritos.
func TestMailQuota_CampaignNeverTakesTheCartReserve(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	st := mailquota.Settings{DailyTotal: 4}
	st = st.WithLimit(mailquota.KindRecovery, mailquota.Limit{Reserve: 2, Cap: 2})
	st = st.WithLimit(mailquota.KindPurchase, mailquota.Limit{})
	st = st.WithLimit(mailquota.KindCampaign, mailquota.Limit{Cap: 4})
	st = st.WithLimit(mailquota.KindTest, mailquota.Limit{})
	setQuota(t, s, st)
	c := startedCampaign(t, s, 6)
	claimed, err := claimUpTo(s, c.ID, "A", 3, custNow)
	if err != nil {
		t.Fatal(err)
	}
	more, err := claimUpTo(s, c.ID, "B", 3, custNow)
	if err != nil || len(claimed)+len(more) != 2 {
		t.Fatalf("con 2 guardados para carritos, a la campaña le quedan 2 de 4: tomó %d %v", len(claimed)+len(more), err)
	}
	for _, cart := range []int64{7, 8} {
		e, err := s.CreateRecoveryEmail(ctx, pendingEmail(cart, custNow))
		if err != nil {
			t.Fatal(err)
		}
		sending := e.WithStatus(recovery.StatusSending, "")
		sending.AttemptedAt = &custNow
		if err := s.ClaimRecoveryEmail(ctx, sending, quotaGate(mailquota.KindRecovery, 1, custNow)); err != nil {
			t.Fatalf("el carrito %d tiene su lugar guardado: %v", cart, err)
		}
	}
	third, err := s.CreateRecoveryEmail(ctx, pendingEmail(9, custNow))
	if err != nil {
		t.Fatal(err)
	}
	sending := third.WithStatus(recovery.StatusSending, "")
	sending.AttemptedAt = &custNow
	if err := s.ClaimRecoveryEmail(ctx, sending, quotaGate(mailquota.KindRecovery, 1, custNow)); !errors.Is(err, mailquota.ErrNoRoom) {
		t.Fatalf("el tercero pasa el tope de carritos: %v", err)
	}
	if got, _ := s.GetRecoveryEmail(ctx, third.ID); got.Status != recovery.StatusPending {
		t.Fatalf("sin lugar el mail sigue pendiente: %s", got.Status)
	}
	// Tomar uno que ya no está pendiente es conflicto, no falta de cupo.
	setQuota(t, s, roomyQuota())
	first, _ := s.GetRecoveryEmail(ctx, 1)
	if err := s.ClaimRecoveryEmail(ctx, first, quotaGate(mailquota.KindRecovery, 1, custNow)); !errors.Is(err, registry.ErrConflict) {
		t.Fatalf("tomar dos veces: %v", err)
	}
}

func TestMailQuota_PurchaseWithoutRoomSavesNothing(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	setQuota(t, s, roomyQuota().WithLimit(mailquota.KindPurchase, mailquota.Limit{Cap: 1}))
	tpl := mustTemplate(t, s, "Gracias", custNow)
	if err := s.ActivatePurchaseTemplate(ctx, tpl.Approved("franco", custNow)); err != nil {
		t.Fatal(err)
	}
	claim := func(order int64, st purchasemail.Status) (bool, error) {
		_, ok, err := s.ClaimPurchaseMail(ctx, purchasemail.Mail{OrderID: order, TemplateID: tpl.ID, Status: st, CreatedAt: custNow},
			quotaGate(mailquota.KindPurchase, 1, custNow))
		return ok, err
	}
	if ok, err := claim(1, purchasemail.StatusSending); err != nil || !ok {
		t.Fatalf("el primero entra: %v %v", ok, err)
	}
	if _, err := claim(2, purchasemail.StatusSending); !errors.Is(err, mailquota.ErrNoRoom) {
		t.Fatalf("el segundo no entra: %v", err)
	}
	if ok, err := claim(3, purchasemail.StatusSkipped); err != nil || !ok {
		t.Fatalf("uno omitido no gasta cupo: %v %v", ok, err)
	}
	// Sin cupo, un pedido que ya tiene mail no corta la pasada: sigue de largo.
	if ok, err := claim(1, purchasemail.StatusSending); err != nil || ok {
		t.Fatalf("pedido ya tratado sin cupo: %v %v", ok, err)
	}
	got, err := s.RecentPurchaseMails(ctx, 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("el pedido sin cupo no quedó guardado: %d mails %v", len(got), err)
	}
}

// Dos servidores durante un deploy: nunca se pasan del tope.
func TestMailQuota_ConcurrentClaimsNeverExceedTheCap(t *testing.T) {
	s := migratedStore(t)
	setQuota(t, s, roomyQuota().WithLimit(mailquota.KindCampaign, mailquota.Limit{Cap: 5}))
	c := startedCampaign(t, s, 20)
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		total int
	)
	for _, label := range []string{"A", "B", "A", "B"} {
		wg.Add(1)
		go func(label string) {
			defer wg.Done()
			got, err := claimUpTo(s, c.ID, label, 10, custNow)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			total += len(got)
			mu.Unlock()
		}(label)
	}
	wg.Wait()
	if total != 5 {
		t.Fatalf("se tomaron %d con un tope de 5", total)
	}
}

func TestMailQuota_WithoutSettingsNothingGoesOut(t *testing.T) {
	s, ctx := migratedStoreNoQuota(t), context.Background()
	e, err := s.CreateRecoveryEmail(ctx, pendingEmail(7, custNow))
	if err != nil {
		t.Fatal(err)
	}
	sending := e.WithStatus(recovery.StatusSending, "")
	sending.AttemptedAt = &custNow
	if err := s.ClaimRecoveryEmail(ctx, sending, quotaGate(mailquota.KindRecovery, 1, custNow)); err == nil {
		t.Fatal("sin cupos configurados no sale nada")
	}
}
