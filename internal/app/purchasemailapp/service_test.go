package purchasemailapp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

var (
	t0  = time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	art = time.FixedZone("ART", -3*3600)
)

type env struct {
	svc      *Service
	store    *fakeStore
	orders   *fakeOrders
	coupons  *fakeCoupons
	mailer   *fakeMailer
	verifier *fakeVerifier
	now      time.Time
}

func newEnv(cap int) *env {
	e := &env{store: newFakeStore(), orders: &fakeOrders{}, coupons: &fakeCoupons{reject: map[string]bool{}},
		mailer: &fakeMailer{}, verifier: &fakeVerifier{identity: "franco"}, now: t0}
	e.store.quota = mailquota.Defaults(mailquota.InitialCaps{Recovery: 100, Purchase: cap, Campaign: 90})
	e.svc = New(Deps{Orders: e.orders, Coupons: e.coupons, Store: e.store, Unsubs: e.store, Mailer: e.mailer,
		Verifier: e.verifier, Links: fakeLinks{}, Quota: fakeQuota{store: e.store, now: func() time.Time { return e.now }}},
		Config{}, art, func() time.Time { return e.now })
	return e
}

// active propone y aprueba una plantilla en t0.
func (e *env) active(t *testing.T) purchasemail.Template {
	t.Helper()
	tpl, err := e.svc.Propose(context.Background(), "¡Gracias!", "Gracias por elegirnos.\n\nTe esperamos <pronto>.")
	if err != nil {
		t.Fatal(err)
	}
	on, err := e.svc.Approve(context.Background(), tpl.ID, "123456")
	if err != nil {
		t.Fatal(err)
	}
	return on
}

func order(id int64, paidAt time.Time) purchasemail.Order {
	return purchasemail.Order{ID: id, Number: id + 1000, ContactEmail: "Maria@Mail.com", ContactName: "María Gómez",
		AcceptsMarketing: true, PaidAt: paidAt, Total: domain.Money{Cents: 5_890_000},
		Items: []recovery.Item{{Name: "Boina", Quantity: 2, Price: domain.Money{Cents: 2_945_000}, ImageURL: "https://cdn/b.jpg"}}}
}

func TestProposeRejectsBadTemplate(t *testing.T) {
	e := newEnv(10)
	if _, err := e.svc.Propose(context.Background(), "", "x"); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("err = %v", err)
	}
}

func TestApprove(t *testing.T) {
	ctx := context.Background()
	e := newEnv(10)
	first := e.active(t)
	if first.Status != purchasemail.TemplateActive || first.ApprovedBy != "franco" || !first.ApprovedAt.Equal(t0) {
		t.Fatalf("activa = %+v", first)
	}
	if r := e.verifier.got[0]; r.Action != ActionApprovePurchaseTemplate || r.SubjectID != first.ID || r.Proof != "123456" {
		t.Fatalf("pedido al verificador = %+v", r)
	}
	if _, err := e.svc.Approve(ctx, first.ID, "1"); !errors.Is(err, purchasemail.ErrNotPending) {
		t.Fatalf("aprobar dos veces: %v", err)
	}

	second, _ := e.svc.Propose(ctx, "Otra", "Texto")
	e.verifier.err = errors.New("código incorrecto")
	if _, err := e.svc.Approve(ctx, second.ID, "000000"); err == nil {
		t.Fatal("con el código mal no se tenía que activar")
	}
	e.verifier.err, e.verifier.identity = nil, ""
	if _, err := e.svc.Approve(ctx, second.ID, "1"); !errors.Is(err, registryapp.ErrApprovalUnverified) {
		t.Fatalf("sin identidad: %v", err)
	}
	e.verifier.identity = "franco"
	e.now = t0.Add(purchasemail.ApprovalTTL)
	if _, err := e.svc.Approve(ctx, second.ID, "1"); !errors.Is(err, purchasemail.ErrApprovalExpired) {
		t.Fatalf("vencida: %v", err)
	}
	if got, _ := e.store.GetPurchaseTemplate(ctx, first.ID); got.Status != purchasemail.TemplateActive {
		t.Fatal("la activa cambió sin una aprobación válida")
	}
}

func TestStop(t *testing.T) {
	ctx := context.Background()
	e := newEnv(10)
	on := e.active(t)
	pending, _ := e.svc.Propose(ctx, "Otra", "Texto")
	if _, err := e.svc.Stop(ctx, pending.ID, "1"); !errors.Is(err, purchasemail.ErrNotActive) {
		t.Fatalf("apagar una pendiente: %v", err)
	}
	off, err := e.svc.Stop(ctx, on.ID, "654321")
	if err != nil || off.Status != purchasemail.TemplateStopped || off.StoppedBy != "franco" {
		t.Fatalf("apagada = %+v %v", off, err)
	}
	if r := e.verifier.got[len(e.verifier.got)-1]; r.Action != ActionStopPurchaseMail || r.SubjectID != on.ID {
		t.Fatalf("pedido al verificador = %+v", r)
	}
	if res, err := e.svc.Run(ctx); err != nil || !res.Off {
		t.Fatalf("apagado y corrió igual: %+v %v", res, err)
	}
}

func TestRunOffWithoutTemplate(t *testing.T) {
	e := newEnv(10)
	e.orders.orders = []purchasemail.Order{order(1, t0)}
	res, err := e.svc.Run(context.Background())
	if err != nil || !res.Off || len(e.mailer.sent) != 0 {
		t.Fatalf("sin plantilla: %+v %v", res, err)
	}
}

func TestRunSendsOncePerPaidOrderAfterApproval(t *testing.T) {
	ctx := context.Background()
	e := newEnv(10)
	tpl := e.active(t)
	e.now = t0.Add(time.Hour)
	e.orders.orders = []purchasemail.Order{order(1, t0.Add(-time.Minute)), order(2, t0.Add(30*time.Minute))}

	res, err := e.svc.Run(ctx)
	if err != nil || res.Sent != 1 || res.Skipped+res.Failed+res.Uncertain != 0 {
		t.Fatalf("pasada = %+v %v", res, err)
	}
	if !e.orders.since.Equal(e.now.AddDate(0, 0, -purchasemail.LookbackDays)) {
		t.Fatalf("desde = %v", e.orders.since)
	}
	out := e.mailer.sent[0]
	if out.To != "maria@mail.com" || out.Subject != tpl.Subject || !strings.HasPrefix(out.IdempotencyKey, "purchase-mail-") ||
		out.UnsubscribeURL == "" {
		t.Fatalf("mail = %+v", out)
	}
	for _, want := range []string{"¡Gracias por tu compra, María!", "MARIA10", "Tu pedido #1002", "Boina", "&lt;pronto&gt;", "Volver a la tienda", DefaultStoreURL} {
		if !strings.Contains(out.HTML, want) {
			t.Errorf("el HTML no tiene %q", want)
		}
	}
	if !strings.Contains(out.Text, "MARIA10") || !strings.Contains(out.Text, "<pronto>") {
		t.Errorf("texto = %s", out.Text)
	}
	c := e.coupons.created[0]
	if c.Code != "MARIA10" || c.Percent != 10 || c.StartDate.Format("2006-01-02") != "2026-12-16" || c.EndDate.Format("2006-01-02") != "2027-01-15" {
		t.Fatalf("cupón = %+v", c)
	}
	m := e.store.mailFor(2)
	if m.Status != purchasemail.StatusSent || m.CouponCode != "MARIA10" || m.CouponID == 0 || m.ProviderID != "re_1" || m.SentAt == nil {
		t.Fatalf("guardado = %+v", m)
	}

	if res, err := e.svc.Run(ctx); err != nil || res.Sent != 0 || len(e.mailer.sent) != 1 {
		t.Fatalf("segunda pasada mandó de nuevo: %+v %v", res, err)
	}
}

func TestRunSkips(t *testing.T) {
	ctx := context.Background()
	e := newEnv(10)
	e.active(t)
	noMkt := order(1, t0)
	noMkt.AcceptsMarketing = false
	unsub := order(2, t0)
	unsub.ContactEmail = "baja@mail.com"
	_ = e.store.Unsubscribe(ctx, "baja@mail.com", t0)
	noMail := order(3, t0)
	noMail.ContactEmail = ""
	e.orders.orders = []purchasemail.Order{noMkt, unsub, noMail}

	res, err := e.svc.Run(ctx)
	if err != nil || res.Skipped != 3 || len(e.mailer.sent) != 0 || len(e.coupons.created) != 0 {
		t.Fatalf("pasada = %+v %v", res, err)
	}
	if m := e.store.mailFor(2); m.Status != purchasemail.StatusSkipped || !strings.Contains(m.Detail, "baja") {
		t.Fatalf("baja = %+v", m)
	}
}

func TestRunCouponCodeTakenTriesNext(t *testing.T) {
	e := newEnv(10)
	e.active(t)
	e.coupons.reject["MARIA10"] = true
	e.orders.orders = []purchasemail.Order{order(1, t0)}
	if res, err := e.svc.Run(context.Background()); err != nil || res.Sent != 1 {
		t.Fatalf("pasada = %+v %v", res, err)
	}
	if m := e.store.mailFor(1); m.CouponCode != "MARIAG10" {
		t.Fatalf("código = %s", m.CouponCode)
	}
}

func TestRunFailures(t *testing.T) {
	cases := map[string]struct {
		setup      func(*env)
		want       purchasemail.Status
		dropCoupon bool
	}{
		"cupón sin respuesta": {func(e *env) { e.coupons.err = domain.NewError(domain.KindUpstream, "tn", errors.New("timeout")) },
			purchasemail.StatusFailed, false},
		"Resend rechaza":  {func(e *env) { e.mailer.err = recovery.ErrMailRejected }, purchasemail.StatusFailed, true},
		"Resend se corta": {func(e *env) { e.mailer.err = errors.New("conexión cortada") }, purchasemail.StatusUncertain, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(10)
			e.active(t)
			c.setup(e)
			e.orders.orders = []purchasemail.Order{order(1, t0)}
			if _, err := e.svc.Run(context.Background()); err != nil {
				t.Fatal(err)
			}
			m := e.store.mailFor(1)
			if m.Status != c.want || m.Detail == "" {
				t.Fatalf("mail = %+v", m)
			}
			if got := len(e.coupons.deleted) == 1; got != c.dropCoupon {
				t.Fatalf("cupones borrados = %v", e.coupons.deleted)
			}
		})
	}
}

func TestRunStopsAtDailyCap(t *testing.T) {
	e := newEnv(2)
	e.active(t)
	e.orders.orders = []purchasemail.Order{order(3, t0.Add(3*time.Minute)), order(1, t0.Add(time.Minute)), order(2, t0.Add(2*time.Minute))}
	res, err := e.svc.Run(context.Background())
	if err != nil || res.Sent != 2 || !res.CapReached {
		t.Fatalf("pasada = %+v %v", res, err)
	}
	if e.store.mailFor(3).ID != 0 {
		t.Fatal("el tercero tenía que quedar para mañana (sale primero el que pagó antes)")
	}
}

func TestRunOrdersError(t *testing.T) {
	e := newEnv(10)
	e.active(t)
	e.orders.err = errors.New("Tiendanube caído")
	if _, err := e.svc.Run(context.Background()); err == nil {
		t.Fatal("tenía que devolver el error")
	}
}

func TestStatusAndUnsubscribe(t *testing.T) {
	ctx := context.Background()
	e := newEnv(10)
	e.active(t)
	e.orders.orders = []purchasemail.Order{order(1, t0)}
	if _, err := e.svc.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Status(ctx, 0); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("limit 0: %v", err)
	}
	ov, err := e.svc.Status(ctx, 10)
	if err != nil || ov.Active == nil || ov.SentToday != 1 || ov.DailyCap != 10 || len(ov.Recent) != 1 {
		t.Fatalf("estado = %+v %v", ov, err)
	}
	to, err := e.svc.Unsubscribe(ctx, ov.Recent[0].ID)
	if err != nil || to != "maria@mail.com" {
		t.Fatalf("baja = %q %v", to, err)
	}
	if out, _ := e.store.IsUnsubscribed(ctx, "maria@mail.com"); !out {
		t.Fatal("no quedó dada de baja")
	}
}

func TestPreviewUsesSample(t *testing.T) {
	e := newEnv(10)
	tpl, _ := purchasemail.NewTemplate("Hola", "Texto <b>", t0)
	html, err := e.svc.Preview(tpl)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"María", "MARIA10", "Producto de ejemplo", "Texto &lt;b&gt;", "15/01"} {
		if !strings.Contains(string(html), want) {
			t.Errorf("la vista previa no tiene %q", want)
		}
	}
}

func TestRunStopsWhenTemplateTurnedOffMidPass(t *testing.T) {
	ctx := context.Background()
	e := newEnv(10)
	on := e.active(t)
	e.mailer.onSend = func() {
		_ = e.store.StopPurchaseTemplate(ctx, on.Stopped("franco", t0))
	}
	e.orders.orders = []purchasemail.Order{order(1, t0), order(2, t0.Add(time.Minute))}
	res, err := e.svc.Run(ctx)
	if err != nil || res.Sent != 1 || !res.Stopped || len(e.mailer.sent) != 1 || len(e.coupons.created) != 1 {
		t.Fatalf("pasada = %+v %v (mails %d)", res, err, len(e.mailer.sent))
	}
}

func TestRunReplacedTemplateIsNotClaimed(t *testing.T) {
	ctx := context.Background()
	e := newEnv(10)
	first := e.active(t)
	e.coupons.onCreate = func() {
		e.coupons.onCreate = nil
		second, _ := e.svc.Propose(ctx, "Nueva", "Texto")
		if _, err := e.svc.Approve(ctx, second.ID, "1"); err != nil {
			t.Error(err)
		}
	}
	e.orders.orders = []purchasemail.Order{order(1, t0), order(2, t0.Add(time.Minute))}
	res, err := e.svc.Run(ctx)
	if err != nil || !res.Stopped || e.store.mailFor(2).ID != 0 {
		t.Fatalf("pasada = %+v %v", res, err)
	}
	if m := e.store.mailFor(1); m.TemplateID != first.ID {
		t.Fatalf("el primero salió con la plantilla %d", m.TemplateID)
	}
}

func TestRunResendRateLimitRetriesLater(t *testing.T) {
	ctx := context.Background()
	e := newEnv(10)
	e.active(t)
	e.mailer.err = errors.Join(recovery.ErrMailRejected, recovery.ErrMailRateLimited)
	e.orders.orders = []purchasemail.Order{order(1, t0), order(2, t0.Add(time.Minute))}

	res, err := e.svc.Run(ctx)
	if err != nil || !res.RetryLater || res.Failed != 0 {
		t.Fatalf("pasada = %+v %v", res, err)
	}
	if e.store.mailFor(1).ID != 0 || e.store.mailFor(2).ID != 0 || len(e.coupons.deleted) != 1 {
		t.Fatalf("el pedido tenía que volver a la fila y el cupón borrarse: %+v %v", e.store.mailFor(1), e.coupons.deleted)
	}

	e.mailer.err = nil
	if res, err := e.svc.Run(ctx); err != nil || res.Sent != 2 {
		t.Fatalf("reintento = %+v %v", res, err)
	}
}

func TestRunCouponRateLimitRetriesLater(t *testing.T) {
	e := newEnv(10)
	e.active(t)
	e.coupons.err = domain.NewError(domain.KindRateLimited, "tn", errors.New("429"))
	e.orders.orders = []purchasemail.Order{order(1, t0)}
	res, err := e.svc.Run(context.Background())
	if err != nil || !res.RetryLater || e.store.mailFor(1).ID != 0 || len(e.mailer.sent) != 0 {
		t.Fatalf("pasada = %+v %v", res, err)
	}
}

func TestRunRechecksUnsubscribeBeforeSending(t *testing.T) {
	ctx := context.Background()
	e := newEnv(10)
	e.active(t)
	e.coupons.onCreate = func() { _ = e.store.Unsubscribe(ctx, "maria@mail.com", t0) }
	e.orders.orders = []purchasemail.Order{order(1, t0)}
	if _, err := e.svc.Run(ctx); err != nil {
		t.Fatal(err)
	}
	m := e.store.mailFor(1)
	if m.Status != purchasemail.StatusSkipped || len(e.mailer.sent) != 0 || len(e.coupons.deleted) != 1 {
		t.Fatalf("mail = %+v, cupones borrados %v", m, e.coupons.deleted)
	}
}

func TestStatusFlagsStuckMails(t *testing.T) {
	ctx := context.Background()
	e := newEnv(10)
	tpl := e.active(t)
	stuck, _, _ := e.store.ClaimPurchaseMail(ctx, purchasemail.Mail{OrderID: 7, TemplateID: tpl.ID, Status: purchasemail.StatusSending, CreatedAt: t0},
		e.svc.d.Quota.Gate(mailquota.KindPurchase, 1))
	e.now = t0.Add(time.Hour)
	ov, err := e.svc.Status(ctx, 10)
	if err != nil || len(ov.Stuck) != 1 || ov.Stuck[0] != stuck.ID {
		t.Fatalf("colgados = %v %v", ov.Stuck, err)
	}
}
