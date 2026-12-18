package campaignapp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
)

var art = time.FixedZone("ART", -3*60*60)

type env struct {
	svc      *Service
	store    *fakeStore
	products *fakeProducts
	coupons  *fakeCoupons
	orders   *fakeOrders
	unsubs   *fakeUnsubs
	mailer   *fakeMailer
	verifier *fakeVerifier
	now      time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{store: newFakeStore(), products: &fakeProducts{products: map[int64]store.Product{1: product(1, 3), 2: product(2, 5)}},
		coupons: &fakeCoupons{}, orders: &fakeOrders{}, unsubs: &fakeUnsubs{out: map[string]bool{}}, mailer: &fakeMailer{},
		verifier: &fakeVerifier{identity: "franco"}, now: time.Date(2026, 12, 17, 15, 0, 0, 0, art)}
	e.svc = New(Deps{Store: e.store, Products: e.products, Coupons: e.coupons, Orders: e.orders, Unsubs: e.unsubs,
		Mailer: e.mailer, Verifier: e.verifier, Links: fakeLinks{}, Quota: fakeQuota{store: e.store, now: func() time.Time { return e.now }}},
		Config{TestRecipients: []string{"franco@x.com"}}, art, func() time.Time { return e.now })
	e.svc.sleep = func(context.Context, time.Duration) error { return nil }
	e.svc.perm = func(n int) []int {
		p := make([]int, n)
		for i := range p {
			p[i] = i
		}
		return p
	}
	for i := range 6 {
		e.store.audience = append(e.store.audience, mailcampaign.Recipient{CustomerID: int64(i + 1),
			Email: "c" + string(rune('1'+i)) + "@x.com", FirstName: "Ana"})
	}
	return e
}

func subjectDraft() mailcampaign.Draft {
	return mailcampaign.Draft{
		Name: "Semana 1", Variable: mailcampaign.VarSubject,
		Versions: []mailcampaign.Version{
			{Subject: "Llegó el verano", Body: "Mirá lo nuevo.", ProductIDs: []int64{1, 2}, SendHour: 10},
			{Subject: "{nombre}, tu sombrero", Body: "Mirá lo nuevo.", ProductIDs: []int64{1, 2}, SendHour: 10},
		},
		StartDate: time.Date(2026, 12, 21, 0, 0, 0, 0, art), DailyLimit: 4, ButtonURL: "https://www.mashats.com.ar/verano",
	}
}

func offerDraft() mailcampaign.Draft {
	d := subjectDraft()
	d.Variable = mailcampaign.VarOffer
	d.Versions = []mailcampaign.Version{
		{Subject: "Verano", Body: "Hola", SendHour: 10},
		{Subject: "Verano", Body: "Hola", SendHour: 10, Offer: mailcampaign.Offer{Kind: mailcampaign.OfferFreeShipping, Code: "ENVIOB"}},
	}
	d.CouponValidDays = 3
	return d
}

func (e *env) propose(t *testing.T, d mailcampaign.Draft) Proposal {
	t.Helper()
	p, err := e.svc.Propose(context.Background(), d)
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	return p
}

func (e *env) approve(t *testing.T, d mailcampaign.Draft) mailcampaign.Campaign {
	t.Helper()
	p := e.propose(t, d)
	c, err := e.svc.Approve(context.Background(), p.Campaign.ID, "123456", e.tested(t, p.Campaign.ID))
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	return c
}

func TestPropose(t *testing.T) {
	e := newEnv(t)
	p := e.propose(t, subjectDraft())
	if p.Campaign.ID == 0 || p.Audience != 6 || p.PerVersion != 3 || p.DaysNeeded != 2 || p.LastDay.Day() != 22 {
		t.Fatalf("propuesta %+v", p)
	}
	if p.Campaign.StartDate.Location() != art || p.Products[1].Price == "" {
		t.Fatalf("fechas o productos mal: %+v", p)
	}
	if len(e.coupons.created) != 0 || len(e.mailer.sent) != 0 {
		t.Fatal("proponer no crea cupones ni manda mails")
	}
}

func TestProposeRejects(t *testing.T) {
	cases := map[string]func(e *env, d *mailcampaign.Draft){
		"sin stock": func(e *env, _ *mailcampaign.Draft) { e.products.products[2] = product(2, 0) },
		"producto que no existe": func(_ *env, d *mailcampaign.Draft) {
			d.Versions[0].ProductIDs, d.Versions[1].ProductIDs = []int64{9}, []int64{9}
		},
		"grupo vacío":   func(e *env, _ *mailcampaign.Draft) { e.store.audience = nil },
		"dos variables": func(_ *env, d *mailcampaign.Draft) { d.Versions[1].SendHour = 20 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			d := subjectDraft()
			mutate(e, &d)
			if _, err := e.svc.Propose(context.Background(), d); domain.KindOf(err) != domain.KindInvalidInput {
				t.Fatalf("esperaba entrada inválida, vino %v", err)
			}
		})
	}
}

func TestApproveSplitsAndCreatesCoupons(t *testing.T) {
	e := newEnv(t)
	c := e.approve(t, offerDraft())
	if c.Status != mailcampaign.StatusSending || c.Recipients != 6 || c.ApprovedBy != "franco" {
		t.Fatalf("aprobada %+v", c)
	}
	if len(e.coupons.created) != 1 || e.coupons.created[0].Code != "ENVIOB" || e.coupons.created[0].Kind != mailcampaign.OfferFreeShipping {
		t.Fatalf("cupones %+v", e.coupons.created)
	}
	// 3 por mitad con cupo de 2: dos días (21 y 22); el cupón dura 3 más y 2 de margen.
	if c.CouponEnd == nil || c.CouponEnd.Day() != 27 || e.coupons.created[0].End.Day() != 27 {
		t.Fatalf("fin del cupón %v", c.CouponEnd)
	}
	if v, _ := c.Version("B"); v.Offer.CouponID != 101 {
		t.Fatalf("la versión B no guardó su cupón: %+v", v)
	}
	a, b := 0, 0
	for _, r := range e.store.recipients {
		if r.Version == "A" {
			a++
		} else {
			b++
		}
	}
	if a != 3 || b != 3 || e.verifier.got[0].Action != ActionApproveMailCampaign {
		t.Fatalf("mitades %d/%d, acción %+v", a, b, e.verifier.got)
	}
	if _, err := e.svc.Approve(context.Background(), c.ID, "123456", ""); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("aprobar dos veces: %v", err)
	}
}

func TestApproveFailures(t *testing.T) {
	t.Run("código malo no crea nada", func(t *testing.T) {
		e := newEnv(t)
		p := e.propose(t, offerDraft())
		e.verifier.err = errors.New("código incorrecto")
		if _, err := e.svc.Approve(context.Background(), p.Campaign.ID, "000000", e.tested(t, p.Campaign.ID)); err == nil {
			t.Fatal("aprobó con un código malo")
		}
		if len(e.coupons.created) != 0 || len(e.store.recipients) != 0 {
			t.Fatal("con un código malo no se crea nada")
		}
	})
	t.Run("vencida", func(t *testing.T) {
		e := newEnv(t)
		p := e.propose(t, offerDraft())
		e.now = e.now.Add(mailcampaign.ApprovalTTL)
		if _, err := e.svc.Approve(context.Background(), p.Campaign.ID, "1", ""); !errors.Is(err, mailcampaign.ErrApprovalExpired) {
			t.Fatalf("vencida: %v", err)
		}
	})
	t.Run("si no se guarda, borra el cupón", func(t *testing.T) {
		e := newEnv(t)
		p := e.propose(t, offerDraft())
		e.store.startErr = errors.New("base caída")
		if _, err := e.svc.Approve(context.Background(), p.Campaign.ID, "1", e.tested(t, p.Campaign.ID)); err == nil {
			t.Fatal("tenía que fallar")
		}
		if len(e.coupons.deleted) != 1 || e.coupons.deleted[0] != 101 {
			t.Fatalf("borrados %v", e.coupons.deleted)
		}
	})
	t.Run("sin stock al aprobar", func(t *testing.T) {
		e := newEnv(t)
		p := e.propose(t, subjectDraft())
		e.products.products[1] = product(1, 0)
		if _, err := e.svc.Approve(context.Background(), p.Campaign.ID, "1", ""); !errors.Is(err, mailcampaign.ErrOutOfStock) {
			t.Fatalf("sin stock: %v", err)
		}
	})
	t.Run("Tiendanube no crea el cupón", func(t *testing.T) {
		e := newEnv(t)
		p := e.propose(t, offerDraft())
		e.coupons.err = recovery.ErrCouponCodeRejected
		if _, err := e.svc.Approve(context.Background(), p.Campaign.ID, "1", e.tested(t, p.Campaign.ID)); !errors.Is(err, recovery.ErrCouponCodeRejected) {
			t.Fatalf("cupón rechazado: %v", err)
		}
		if got, _ := e.svc.Get(context.Background(), p.Campaign.ID); got.Status != mailcampaign.StatusPending {
			t.Fatal("la campaña no tenía que arrancar")
		}
	})
}

func TestRunSendsByHourAndQuota(t *testing.T) {
	e := newEnv(t)
	c := e.approve(t, subjectDraft())
	ctx := context.Background()

	e.now = time.Date(2026, 12, 21, 9, 30, 0, 0, art)
	if res, _ := e.svc.Run(ctx); res.Sent != 0 {
		t.Fatal("salió antes de la hora")
	}
	e.now = time.Date(2026, 12, 21, 10, 5, 0, 0, art)
	res, err := e.svc.Run(ctx)
	if err != nil || res.Sent != 4 {
		t.Fatalf("primer día: %+v %v", res, err)
	}
	if res, _ := e.svc.Run(ctx); res.Sent != 0 {
		t.Fatal("pasó el cupo del día")
	}
	first, second := e.mailer.sent[0], e.mailer.sent[2] // A sale entera y después B
	if first.Subject != "Llegó el verano" || second.Subject != "Ana, tu sombrero" {
		t.Fatalf("asuntos %q / %q", first.Subject, second.Subject)
	}
	if !strings.Contains(first.HTML, "utm_content=A") || !strings.Contains(second.HTML, "utm_content=B") ||
		!strings.Contains(first.HTML, "utm_campaign=campana-1") || !strings.Contains(first.HTML, "¡Hola, Ana!") {
		t.Fatal("faltan las marcas de la mitad o el saludo")
	}
	if first.UnsubscribeURL == "" || first.IdempotencyKey == "" {
		t.Fatal("falta la baja o la clave del envío")
	}

	e.now = time.Date(2026, 12, 22, 10, 0, 0, 0, art)
	res, _ = e.svc.Run(ctx)
	if res.Sent != 2 || len(res.Finished) != 1 {
		t.Fatalf("segundo día: %+v", res)
	}
	if got, _ := e.svc.Get(ctx, c.ID); got.Status != mailcampaign.StatusDone {
		t.Fatalf("estado %s", got.Status)
	}
}

func TestRunRespectsGlobalCapAndSkips(t *testing.T) {
	e := newEnv(t)
	d := subjectDraft()
	d.DailyLimit = 2
	e.approve(t, d)
	e.store.setCampaignCap(1) // otra campaña o un tope bajado después en /cupos
	e.unsubs.out["c1@x.com"] = true
	e.now = time.Date(2026, 12, 21, 11, 0, 0, 0, art)
	// El dado de baja no gasta lugar; después de uno enviado se llena el tope y B no sale.
	res, _ := e.svc.Run(context.Background())
	if res.Skipped != 1 || res.Sent != 1 || !res.CapReached {
		t.Fatalf("pasada %+v", res)
	}
}

func TestRunErrorsFromResend(t *testing.T) {
	e := newEnv(t)
	e.approve(t, subjectDraft())
	e.now = time.Date(2026, 12, 21, 11, 0, 0, 0, art)
	e.mailer.err = recovery.ErrMailRateLimited
	res, err := e.svc.Run(context.Background())
	if err != nil || !res.RetryLater || e.store.byStatus(mailcampaign.RecipientPending) != 6 {
		t.Fatalf("429: %+v %v", res, err)
	}
	e.mailer.err = recovery.ErrMailRejected
	res, _ = e.svc.Run(context.Background())
	if res.Failed != 4 {
		t.Fatalf("rechazados %+v", res)
	}
	e.mailer.err = errors.New("timeout")
	e.now = e.now.AddDate(0, 0, 1)
	res, _ = e.svc.Run(context.Background())
	if res.Uncertain != 2 {
		t.Fatalf("en duda %+v", res)
	}
}

func TestRunAutoStops(t *testing.T) {
	t.Run("rebotes", func(t *testing.T) {
		e := newEnv(t)
		c := e.approve(t, subjectDraft())
		e.store.health = mailcampaign.Health{Sent: 50, Bounced: 5}
		e.now = time.Date(2026, 12, 21, 11, 0, 0, 0, art)
		res, _ := e.svc.Run(context.Background())
		got, _ := e.svc.Get(context.Background(), c.ID)
		if res.Sent != 0 || len(res.Stopped) != 1 || got.Status != mailcampaign.StatusStopped || !strings.Contains(got.Detail, "rebot") {
			t.Fatalf("freno %+v %+v", res, got)
		}
	})
	t.Run("sin stock", func(t *testing.T) {
		e := newEnv(t)
		e.approve(t, subjectDraft())
		e.products.products[1], e.products.products[2] = product(1, 0), product(2, 0)
		e.now = time.Date(2026, 12, 21, 11, 0, 0, 0, art)
		res, _ := e.svc.Run(context.Background())
		if res.Sent != 0 || len(res.Stopped) != 1 {
			t.Fatalf("sin stock %+v", res)
		}
	})
	t.Run("un producto sin stock no sale en el mail", func(t *testing.T) {
		e := newEnv(t)
		e.approve(t, subjectDraft())
		e.products.products[2] = product(2, 0)
		e.now = time.Date(2026, 12, 21, 11, 0, 0, 0, art)
		res, _ := e.svc.Run(context.Background())
		if res.Sent != 4 || strings.Contains(e.mailer.sent[0].HTML, "Piluso 2") || !strings.Contains(e.mailer.sent[0].HTML, "Piluso 1") {
			t.Fatalf("pasada %+v", res)
		}
	})
	t.Run("cupón que ya no alcanza", func(t *testing.T) {
		e := newEnv(t)
		e.approve(t, offerDraft())
		e.now = time.Date(2026, 12, 25, 11, 0, 0, 0, art) // el cupón vence el 27 y dura 3 días
		res, _ := e.svc.Run(context.Background())
		if res.Sent != 0 || len(res.Stopped) != 1 {
			t.Fatalf("cupón %+v", res)
		}
	})
}

func TestOfferMailShowsTheCoupon(t *testing.T) {
	e := newEnv(t)
	e.approve(t, offerDraft())
	e.now = time.Date(2026, 12, 21, 11, 0, 0, 0, art)
	if _, err := e.svc.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	var withCode, without int
	for _, m := range e.mailer.sent {
		if strings.Contains(m.HTML, "ENVIOB") && strings.Contains(m.Text, "Envío gratis con el código ENVIOB") {
			withCode++
		} else {
			without++
		}
	}
	if withCode != 2 || without != 2 {
		t.Fatalf("con cupón %d, sin cupón %d", withCode, without)
	}
}

func TestRunKeepsPeopleWhenTheUnsubscribeCheckFails(t *testing.T) {
	e := newEnv(t)
	e.approve(t, subjectDraft())
	e.now = time.Date(2026, 12, 21, 11, 0, 0, 0, art)
	e.unsubs.err = errors.New("base caída")
	if _, err := e.svc.Run(context.Background()); err == nil {
		t.Fatal("la pasada tenía que cortarse")
	}
	if e.store.byStatus(mailcampaign.RecipientPending) != 6 || len(e.mailer.sent) != 0 {
		t.Fatal("quien no se pudo revisar tiene que volver a la fila")
	}
}

func TestApproveChecksBeforeSpendingTheCode(t *testing.T) {
	e := newEnv(t)
	d := subjectDraft()
	d.StartDate = time.Date(2026, 12, 17, 0, 0, 0, 0, art)
	p := e.propose(t, d)
	e.store.audience = nil
	if _, err := e.svc.Approve(context.Background(), p.Campaign.ID, "1", ""); !errors.Is(err, mailcampaign.ErrNoRecipients) {
		t.Fatalf("grupo vacío: %v", err)
	}
	if len(e.verifier.got) != 0 {
		t.Fatal("el código no se tiene que gastar si no se puede aprobar")
	}
	e.store.audience = []mailcampaign.Recipient{{CustomerID: 1, Email: "c1@x.com"}}
	e.now = time.Date(2026, 12, 18, 9, 0, 0, 0, art) // la campaña arrancaba el 17
	if _, err := e.svc.Approve(context.Background(), p.Campaign.ID, "1", ""); !errors.Is(err, mailcampaign.ErrInvalid) {
		t.Fatalf("inicio pasado: %v", err)
	}
}

func TestApproveKeepsCouponsWhenTheSaveLanded(t *testing.T) {
	e := newEnv(t)
	p := e.propose(t, offerDraft())
	e.store.startErrAfter = errors.New("se cortó la conexión")
	if _, err := e.svc.Approve(context.Background(), p.Campaign.ID, "1", e.tested(t, p.Campaign.ID)); err != nil {
		t.Fatalf("guardó bien: %v", err)
	}
	if len(e.coupons.deleted) != 0 {
		t.Fatal("se borraron los cupones de una campaña que sale")
	}
}

func TestRunIgnoresACampaignStoppedMeanwhile(t *testing.T) {
	e := newEnv(t)
	c := e.approve(t, subjectDraft())
	e.store.health = mailcampaign.Health{Sent: 50, Bounced: 5}
	e.store.stopConflict = true
	e.now = time.Date(2026, 12, 21, 11, 0, 0, 0, art)
	res, err := e.svc.Run(context.Background())
	if err != nil || len(res.Stopped) != 0 {
		t.Fatalf("pasada %+v %v (campaña %d)", res, err, c.ID)
	}
}

func TestStopAndUnsubscribe(t *testing.T) {
	e := newEnv(t)
	c := e.approve(t, subjectDraft())
	ctx := context.Background()
	if err := e.svc.Unsubscribe(ctx, 1); err != nil || !e.unsubs.out["c1@x.com"] {
		t.Fatalf("baja: %v", err)
	}
	off, err := e.svc.Stop(ctx, c.ID, "123456")
	if err != nil || off.Status != mailcampaign.StatusStopped || e.verifier.got[1].Action != ActionStopMailCampaign {
		t.Fatalf("frenar: %+v %v", off, err)
	}
	if _, err := e.svc.Stop(ctx, c.ID, "123456"); !errors.Is(err, mailcampaign.ErrNotSending) {
		t.Fatalf("frenar dos veces: %v", err)
	}
	if e.store.byStatus(mailcampaign.RecipientPending) != 0 {
		t.Fatal("quedó gente esperando en una campaña frenada")
	}
	list, err := e.svc.List(ctx, 5)
	if err != nil || len(list) != 1 {
		t.Fatalf("lista %v %v", list, err)
	}
	if _, err := e.svc.List(ctx, 0); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("limit 0: %v", err)
	}
}

func TestResultsCountsSalesInTheWindow(t *testing.T) {
	e := newEnv(t)
	c := e.approve(t, offerDraft())
	e.now = time.Date(2026, 12, 21, 11, 0, 0, 0, art)
	if _, err := e.svc.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	sentAt := e.now
	e.coupons.uses = 3
	e.orders.orders = []purchasemail.Order{
		{ID: 1, ContactEmail: "C1@x.com", PaidAt: sentAt.Add(48 * time.Hour), Total: domain.Money{Cents: 100_00}},
		{ID: 2, ContactEmail: "c1@x.com", PaidAt: sentAt.Add(72 * time.Hour), Total: domain.Money{Cents: 50_00}},
		{ID: 3, ContactEmail: "c2@x.com", PaidAt: sentAt.Add(8 * 24 * time.Hour), Total: domain.Money{Cents: 999_00}},
		{ID: 4, ContactEmail: "otro@x.com", PaidAt: sentAt.Add(time.Hour), Total: domain.Money{Cents: 1}},
	}
	rep, err := e.svc.Results(context.Background(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	a, b := rep.Versions[0], rep.Versions[1]
	if a.Buyers != 1 || a.Orders != 2 || a.Revenue.Cents != 150_00 || a.CouponUses != 0 {
		t.Fatalf("A %+v", a)
	}
	if b.Buyers != 0 || b.CouponUses != 3 || rep.SalesError != "" {
		t.Fatalf("B %+v", b)
	}
}

func TestPreviewShowsEachVersion(t *testing.T) {
	e := newEnv(t)
	p := e.propose(t, offerDraft())
	prev, err := e.svc.Preview(context.Background(), p.Campaign)
	if err != nil || len(prev) != 2 {
		t.Fatalf("vista previa %v %v", prev, err)
	}
	if !strings.Contains(string(prev[1].Body), "la fecha que se fija al aprobar") || prev[0].Label != "A" {
		t.Fatal("la vista previa de B tiene que mostrar el cupón sin fecha")
	}
}

func TestAudienceSize(t *testing.T) {
	e := newEnv(t)
	p := e.propose(t, subjectDraft())
	if n, err := e.svc.AudienceSize(context.Background(), p.Campaign); err != nil || n != 6 {
		t.Fatalf("%d %v", n, err)
	}
	e.store.audience = nil
	if _, err := e.svc.AudienceSize(context.Background(), p.Campaign); !errors.Is(err, mailcampaign.ErrNoRecipients) {
		t.Fatalf("vacío: %v", err)
	}
}
