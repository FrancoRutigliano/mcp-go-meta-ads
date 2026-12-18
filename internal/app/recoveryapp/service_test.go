package recoveryapp

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

var (
	now     = time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	baires  = time.FixedZone("ART", -3*3600)
	cartURL = "https://www.mashats.com.ar/checkout/v3/proxy/7/tok"
)

// --- dobles ---

type fakeCheckouts struct {
	carts     map[int64]recovery.Checkout
	getErr    error
	couponErr error
	coupons   []int64
	since     time.Time
}

func (f *fakeCheckouts) ListAbandonedCheckouts(_ context.Context, since time.Time) ([]recovery.Checkout, error) {
	f.since = since
	var out []recovery.Checkout
	for _, c := range f.carts {
		out = append(out, c)
	}
	return out, nil
}

func (f *fakeCheckouts) GetCheckout(_ context.Context, id int64) (recovery.Checkout, error) {
	if f.getErr != nil {
		return recovery.Checkout{}, f.getErr
	}
	c, ok := f.carts[id]
	if !ok {
		return recovery.Checkout{}, domain.NewError(domain.KindNotFound, "fake", errors.New("no existe"))
	}
	return c, nil
}

func (f *fakeCheckouts) AssignCoupon(_ context.Context, _ int64, coupon int64) error {
	f.coupons = append(f.coupons, coupon)
	return f.couponErr
}

type fakeStore struct {
	mu       sync.Mutex
	emails   map[int64]recovery.Email
	nextID   int64
	unsub    map[string]bool
	attempts int
	quota    mailquota.Settings
}

func newFakeStore() *fakeStore {
	return &fakeStore{emails: map[int64]recovery.Email{}, unsub: map[string]bool{}, quota: recoveryQuota(2)}
}

// recoveryQuota son los cupos con cap mails de carrito por día.
func recoveryQuota(cap int) mailquota.Settings {
	return mailquota.Defaults(mailquota.InitialCaps{Recovery: cap, Purchase: 30, Campaign: 90})
}

func (f *fakeStore) CreateRecoveryEmail(_ context.Context, e recovery.Email) (recovery.Email, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, old := range f.emails {
		if old.CheckoutID == e.CheckoutID && old.Status.Blocks() {
			return recovery.Email{}, recovery.ErrAlreadyProposed
		}
	}
	f.nextID++
	e.ID = f.nextID
	f.emails[e.ID] = e
	return e, nil
}

func (f *fakeStore) GetRecoveryEmail(_ context.Context, id int64) (recovery.Email, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.emails[id]
	if !ok {
		return recovery.Email{}, domain.NewError(domain.KindNotFound, "fake", errors.New("no existe"))
	}
	return e, nil
}

func (f *fakeStore) BlockingRecoveryEmail(_ context.Context, checkoutID int64) (recovery.Email, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.emails {
		if e.CheckoutID == checkoutID && e.Status.Blocks() {
			return e, true, nil
		}
	}
	return recovery.Email{}, false, nil
}

func (f *fakeStore) UpdateRecoveryEmail(_ context.Context, e recovery.Email, from recovery.Status) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.emails[e.ID].Status != from {
		return registry.ErrConflict
	}
	f.emails[e.ID] = e
	return nil
}

// usage cuenta lo usado hoy como la base (con f.mu tomado).
func (f *fakeStore) usage() mailquota.Usage {
	n := f.attempts
	for _, e := range f.emails {
		if e.Status == recovery.StatusSending || e.Status == recovery.StatusSent || e.Status == recovery.StatusUncertain {
			n++
		}
	}
	return mailquota.Usage{Day: map[mailquota.Kind]int{mailquota.KindRecovery: n}, Month: n}
}

func (f *fakeStore) ClaimRecoveryEmail(_ context.Context, e recovery.Email, g mailquota.Gate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.quota.Allows(f.usage(), g.Kind, g.Mails) {
		return mailquota.ErrNoRoom
	}
	if f.emails[e.ID].Status != recovery.StatusPending {
		return registry.ErrConflict
	}
	f.emails[e.ID] = e
	return nil
}

// Kind y Gate hacen del doble también el cupo de mails.
func (f *fakeStore) Kind(_ context.Context, k mailquota.Kind) (mailquota.KindReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.quota.Report(f.usage()).Kinds {
		if r.Kind == k {
			return r, nil
		}
	}
	return mailquota.KindReport{}, nil
}

func (f *fakeStore) Gate(k mailquota.Kind, mails int) mailquota.Gate {
	return mailquota.Gate{Kind: k, Mails: mails, Window: mailquota.WindowAt(now, baires)}
}

func (f *fakeStore) PendingRecoveryEmails(_ context.Context, until time.Time, limit int) ([]recovery.Email, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []recovery.Email
	for id := int64(1); id <= f.nextID && len(out) < limit; id++ {
		e, ok := f.emails[id]
		if ok && e.Status == recovery.StatusPending && e.CreatedAt.Before(until) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeStore) IsUnsubscribed(_ context.Context, a string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.unsub[a], nil
}

func (f *fakeStore) Unsubscribe(_ context.Context, a string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unsub[a] = true
	return nil
}

type fakeMailer struct {
	sent   []ports.OutgoingMail
	err    error
	before func() // corre al llamar a Send, antes de mandar
}

func (f *fakeMailer) Send(_ context.Context, m ports.OutgoingMail) (string, error) {
	if f.before != nil {
		f.before()
	}
	if f.err != nil {
		return "", f.err
	}
	f.sent = append(f.sent, m)
	return "re_1", nil
}

type fakeVerifier struct {
	calls   int
	err     error
	actions []string
}

func (f *fakeVerifier) Verify(_ context.Context, r registryapp.ApprovalRequest) (string, error) {
	f.calls++
	f.actions = append(f.actions, r.Action)
	if r.Action != ActionApproveRecoveryEmail && r.Action != ActionApproveRecoveryBatch {
		return "", errors.New("acción equivocada")
	}
	if f.err != nil {
		return "", f.err
	}
	return "franco (código de 6 dígitos)", nil
}

type fakeLinks struct{}

func (fakeLinks) Unsubscribe(id int64) string {
	return "https://mcp.example/baja?id=" + string(rune('0'+id))
}

type rig struct {
	svc      *Service
	carts    *fakeCheckouts
	store    *fakeStore
	mailer   *fakeMailer
	verifier *fakeVerifier
	coupons  *fakeCoupons
}

func openCart(id int64, created time.Time) recovery.Checkout {
	return recovery.Checkout{ID: id, ContactName: "Ana", ContactEmail: "Ana@Example.com", Total: domain.Money{Cents: 2990000},
		RecoveryURL: cartURL, CreatedAt: created,
		Items: []recovery.Item{{ProductID: 1, Name: "Aros Flor rojo", Quantity: 1, Price: domain.Money{Cents: 2990000}}}}
}

func newRig(t *testing.T) rig {
	t.Helper()
	r := rig{carts: &fakeCheckouts{carts: map[int64]recovery.Checkout{7: openCart(7, now.Add(-2*time.Hour))}},
		store: newFakeStore(), mailer: &fakeMailer{}, verifier: &fakeVerifier{}, coupons: newFakeCoupons()}
	r.svc = New(Deps{Checkouts: r.carts, Store: r.store, Mailer: r.mailer, Verifier: r.verifier, Links: fakeLinks{}, Coupons: r.coupons,
		Quota: r.store}, Config{}, baires, func() time.Time { return now })
	return r
}

func draft() recovery.Draft {
	return recovery.Draft{CheckoutID: 7, Subject: " Tus aros te esperan ", Body: "Hola Ana, volvé a tu carrito: " + cartURL}
}

func (r rig) propose(t *testing.T) recovery.Email {
	t.Helper()
	e, err := r.svc.Propose(context.Background(), draft())
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// --- lectura ---

func TestListAbandoned_DefaultsTo7DaysAndKeepsOnlyRecoverable(t *testing.T) {
	r := newRig(t)
	done := now
	completed := openCart(8, now.Add(-time.Hour))
	completed.CompletedAt = &done
	noMail := openCart(9, now.Add(-time.Hour))
	noMail.ContactEmail = ""
	r.carts.carts[8], r.carts.carts[9] = completed, noMail

	got, err := r.svc.ListAbandoned(context.Background(), 0)

	if err != nil {
		t.Fatal(err)
	}
	if got.Days != 7 || !r.carts.since.Equal(now.AddDate(0, 0, -7)) {
		t.Fatalf("período = %d días desde %v", got.Days, r.carts.since)
	}
	if len(got.Checkouts) != 1 || got.Checkouts[0].ID != 7 || got.Summary.Count != 1 || got.Summary.Total.Cents != 2990000 {
		t.Fatalf("carritos = %+v", got)
	}
}

func TestListAbandoned_RejectsMoreThan30Days(t *testing.T) {
	for _, days := range []int{31, -1} {
		if _, err := newRig(t).svc.ListAbandoned(context.Background(), days); domain.KindOf(err) != domain.KindInvalidInput {
			t.Errorf("%d días: err = %v", days, err)
		}
	}
}

// --- propuesta ---

func TestPropose_SavesPendingWithoutSending(t *testing.T) {
	r := newRig(t)
	e := r.propose(t)
	if e.ID == 0 || e.Status != recovery.StatusPending || e.To != "ana@example.com" || e.Subject != "Tus aros te esperan" {
		t.Fatalf("propuesta = %+v", e)
	}
	if len(r.mailer.sent) != 0 || r.verifier.calls != 0 {
		t.Fatal("proponer no manda ni verifica")
	}
}

func TestPropose_Refusals(t *testing.T) {
	done := now
	cases := map[string]func(r rig) recovery.Draft{
		"completado": func(r rig) recovery.Draft {
			c := r.carts.carts[7]
			c.CompletedAt = &done
			r.carts.carts[7] = c
			return draft()
		},
		"de 31 días": func(r rig) recovery.Draft {
			r.carts.carts[7] = openCart(7, now.AddDate(0, 0, -31))
			return draft()
		},
		"dado de baja": func(r rig) recovery.Draft {
			r.store.unsub["ana@example.com"] = true
			return draft()
		},
		"carrito sin link": func(r rig) recovery.Draft {
			c := r.carts.carts[7]
			c.RecoveryURL = ""
			r.carts.carts[7] = c
			return draft()
		},
		"segundo mail": func(r rig) recovery.Draft {
			r.propose(t)
			return draft()
		},
	}
	for name, setup := range cases {
		r := newRig(t)
		if _, err := r.svc.Propose(context.Background(), setup(r)); domain.KindOf(err) != domain.KindInvalidInput {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestPropose_ExpiredPendingFreesTheCart(t *testing.T) {
	r := newRig(t)
	old := r.propose(t)
	old.CreatedAt = now.Add(-49 * time.Hour)
	r.store.emails[old.ID] = old

	again, err := r.svc.Propose(context.Background(), draft())

	if err != nil || again.ID == old.ID {
		t.Fatalf("nueva propuesta = %+v, err = %v", again, err)
	}
	if r.store.emails[old.ID].Status != recovery.StatusExpired {
		t.Fatalf("la vieja quedó %s", r.store.emails[old.ID].Status)
	}
}

// --- aprobación y envío ---

func TestApprove_SendsOnceWithUnsubscribeAndRecordsIt(t *testing.T) {
	r := newRig(t)
	e := r.propose(t)

	got, err := r.svc.Approve(context.Background(), e.ID, "123456")

	if err != nil {
		t.Fatal(err)
	}
	if got.Status != recovery.StatusSent || got.ProviderID != "re_1" || got.ApprovedBy == "" || got.SentAt == nil {
		t.Fatalf("mail = %+v", got)
	}
	if r.store.emails[e.ID].Status != recovery.StatusSent {
		t.Fatal("el envío no quedó guardado")
	}
	m := r.mailer.sent[0]
	if m.To != "ana@example.com" || !strings.Contains(m.HTML, "Terminar mi compra") || !strings.Contains(m.Text, cartURL) || !strings.Contains(m.Text, "date de baja acá: "+m.UnsubscribeURL) ||
		m.IdempotencyKey != "recovery-email-1" {
		t.Fatalf("mail enviado = %+v", m)
	}
	if _, err := r.svc.Approve(context.Background(), e.ID, "654321"); !errors.Is(err, recovery.ErrNotPending) || len(r.mailer.sent) != 1 {
		t.Fatalf("segunda aprobación: err = %v, enviados = %d", err, len(r.mailer.sent))
	}
}

func TestApprove_SkipsWhenCartCompletedMeanwhile(t *testing.T) {
	r := newRig(t)
	e := r.propose(t)
	done := now
	c := r.carts.carts[7]
	c.CompletedAt = &done
	r.carts.carts[7] = c

	got, err := r.svc.Approve(context.Background(), e.ID, "123456")

	if err != nil || got.Status != recovery.StatusSkipped || len(r.mailer.sent) != 0 {
		t.Fatalf("mail = %+v, err = %v, enviados = %d", got, err, len(r.mailer.sent))
	}
	if _, err := r.svc.Propose(context.Background(), draft()); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatal("a un carrito omitido no se le propone otro")
	}
}

func TestApprove_SkipsWhenUnsubscribedMeanwhile(t *testing.T) {
	r := newRig(t)
	e := r.propose(t)
	r.store.unsub["ana@example.com"] = true
	if got, _ := r.svc.Approve(context.Background(), e.ID, "123456"); got.Status != recovery.StatusSkipped || len(r.mailer.sent) != 0 {
		t.Fatalf("mail = %+v", got)
	}
}

func TestApprove_MailerOutcomes(t *testing.T) {
	cases := map[string]struct {
		err  error
		want recovery.Status
	}{
		"rechazo seguro": {errors.Join(recovery.ErrMailRejected, errors.New("422")), recovery.StatusFailed},
		"en duda":        {errors.New("timeout"), recovery.StatusUncertain},
	}
	for name, tc := range cases {
		r := newRig(t)
		r.mailer.err = tc.err
		e := r.propose(t)
		got, err := r.svc.Approve(context.Background(), e.ID, "123456")
		if err != nil || got.Status != tc.want || r.store.emails[e.ID].Status != tc.want {
			t.Errorf("%s: mail = %s, err = %v", name, got.Status, err)
		}
	}
}

func TestApprove_DailyCapIsCheckedBeforeSpendingTheCode(t *testing.T) {
	r := newRig(t)
	r.store.attempts = 2
	e := r.propose(t)

	_, err := r.svc.Approve(context.Background(), e.ID, "123456")

	if !errors.Is(err, recovery.ErrDailyCapReached) || r.verifier.calls != 0 || len(r.mailer.sent) != 0 {
		t.Fatalf("err = %v, verificaciones = %d", err, r.verifier.calls)
	}
	if r.store.emails[e.ID].Status != recovery.StatusPending {
		t.Fatal("queda pendiente para aprobarlo otro día")
	}
}

func TestApprove_WrongCodeKeepsItPending(t *testing.T) {
	r := newRig(t)
	r.verifier.err = registryapp.ErrApprovalUnverified
	e := r.propose(t)
	if _, err := r.svc.Approve(context.Background(), e.ID, "000000"); !errors.Is(err, registryapp.ErrApprovalUnverified) {
		t.Fatalf("err = %v", err)
	}
	if r.store.emails[e.ID].Status != recovery.StatusPending || len(r.mailer.sent) != 0 {
		t.Fatal("con código incorrecto no sale nada")
	}
}

func TestApprove_ExpiredProposal(t *testing.T) {
	r := newRig(t)
	e := r.propose(t)
	e.CreatedAt = now.Add(-48 * time.Hour)
	r.store.emails[e.ID] = e
	if _, err := r.svc.Approve(context.Background(), e.ID, "123456"); !errors.Is(err, recovery.ErrApprovalExpired) || r.verifier.calls != 0 {
		t.Fatalf("err = %v", err)
	}
	if r.store.emails[e.ID].Status != recovery.StatusExpired {
		t.Fatal("la propuesta vencida queda marcada")
	}
}

func TestUnsubscribe_BlocksFutureProposals(t *testing.T) {
	r := newRig(t)
	e := r.propose(t)
	addr, err := r.svc.Unsubscribe(context.Background(), e.ID)
	if err != nil || addr != "ana@example.com" {
		t.Fatalf("baja = %q, %v", addr, err)
	}
	r.carts.carts[8] = openCart(8, now.Add(-time.Hour))
	d := draft()
	d.CheckoutID = 8
	if _, err := r.svc.Propose(context.Background(), d); !errors.Is(err, recovery.ErrUnsubscribed) {
		t.Fatalf("err = %v", err)
	}
}
