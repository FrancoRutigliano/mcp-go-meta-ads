package purchasemailapp

import (
	"context"
	"sync"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

type fakeStore struct {
	mu        sync.Mutex
	templates map[int64]purchasemail.Template
	mails     map[int64]purchasemail.Mail
	byOrder   map[int64]int64
	next      int64
	unsubs    map[string]bool
	quota     mailquota.Settings
}

func newFakeStore() *fakeStore {
	return &fakeStore{templates: map[int64]purchasemail.Template{}, mails: map[int64]purchasemail.Mail{},
		byOrder: map[int64]int64{}, unsubs: map[string]bool{}}
}

func (f *fakeStore) CreatePurchaseTemplate(_ context.Context, t purchasemail.Template) (purchasemail.Template, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	t.ID = f.next
	f.templates[t.ID] = t
	return t, nil
}

func (f *fakeStore) GetPurchaseTemplate(_ context.Context, id int64) (purchasemail.Template, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.templates[id]
	if !ok {
		return t, domain.NewError(domain.KindNotFound, "fake", registry.ErrConflict)
	}
	return t, nil
}

func (f *fakeStore) ActivePurchaseTemplate(context.Context) (purchasemail.Template, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.templates {
		if t.Status == purchasemail.TemplateActive {
			return t, true, nil
		}
	}
	return purchasemail.Template{}, false, nil
}

func (f *fakeStore) ActivatePurchaseTemplate(_ context.Context, t purchasemail.Template) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.templates[t.ID].Status != purchasemail.TemplatePending {
		return registry.ErrConflict
	}
	for id, old := range f.templates {
		if old.Status == purchasemail.TemplateActive {
			old.Status = purchasemail.TemplateReplaced
			f.templates[id] = old
		}
	}
	f.templates[t.ID] = t
	return nil
}

func (f *fakeStore) StopPurchaseTemplate(_ context.Context, t purchasemail.Template) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.templates[t.ID].Status != purchasemail.TemplateActive {
		return registry.ErrConflict
	}
	f.templates[t.ID] = t
	return nil
}

func (f *fakeStore) ClaimPurchaseMail(_ context.Context, m purchasemail.Mail, g mailquota.Gate) (purchasemail.Mail, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if m.Status == purchasemail.StatusSending && !f.quota.Allows(f.usage(g.Window.Day), g.Kind, g.Mails) {
		return purchasemail.Mail{}, false, mailquota.ErrNoRoom
	}
	if _, ok := f.byOrder[m.OrderID]; ok || f.templates[m.TemplateID].Status != purchasemail.TemplateActive {
		return purchasemail.Mail{}, false, nil
	}
	f.next++
	m.ID = f.next
	f.mails[m.ID], f.byOrder[m.OrderID] = m, m.ID
	return m, true, nil
}

func (f *fakeStore) ReleasePurchaseMail(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.mails[id]
	if !ok || m.Status != purchasemail.StatusSending {
		return registry.ErrConflict
	}
	delete(f.mails, id)
	delete(f.byOrder, m.OrderID)
	return nil
}

func (f *fakeStore) UpdatePurchaseMail(_ context.Context, m purchasemail.Mail, from purchasemail.Status) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mails[m.ID].Status != from {
		return registry.ErrConflict
	}
	f.mails[m.ID] = m
	return nil
}

func (f *fakeStore) GetPurchaseMail(_ context.Context, id int64) (purchasemail.Mail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.mails[id]
	if !ok {
		return m, domain.NewError(domain.KindNotFound, "fake", registry.ErrConflict)
	}
	return m, nil
}

// usage cuenta lo usado desde since como la base (con f.mu tomado).
func (f *fakeStore) usage(since time.Time) mailquota.Usage {
	n := 0
	for _, m := range f.mails {
		if !m.CreatedAt.Before(since) && (m.Status == purchasemail.StatusSending || m.Status == purchasemail.StatusSent ||
			m.Status == purchasemail.StatusUncertain) {
			n++
		}
	}
	return mailquota.Usage{Day: map[mailquota.Kind]int{mailquota.KindPurchase: n}, Month: n}
}

// fakeQuota es el cupo leído del doble de la base.
type fakeQuota struct {
	store *fakeStore
	now   func() time.Time
}

func (q fakeQuota) Kind(_ context.Context, k mailquota.Kind) (mailquota.KindReport, error) {
	q.store.mu.Lock()
	defer q.store.mu.Unlock()
	w := mailquota.WindowAt(q.now(), art)
	for _, r := range q.store.quota.Report(q.store.usage(w.Day)).Kinds {
		if r.Kind == k {
			return r, nil
		}
	}
	return mailquota.KindReport{}, nil
}

func (q fakeQuota) Gate(k mailquota.Kind, mails int) mailquota.Gate {
	return mailquota.Gate{Kind: k, Mails: mails, Window: mailquota.WindowAt(q.now(), art)}
}

func (f *fakeStore) RecentPurchaseMails(_ context.Context, limit int) ([]purchasemail.Mail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []purchasemail.Mail
	for _, m := range f.mails {
		out = append(out, m)
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeStore) IsUnsubscribed(_ context.Context, a string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.unsubs[a], nil
}

func (f *fakeStore) Unsubscribe(_ context.Context, a string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unsubs[a] = true
	return nil
}

func (f *fakeStore) mailFor(orderID int64) purchasemail.Mail {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mails[f.byOrder[orderID]]
}

type fakeOrders struct {
	orders []purchasemail.Order
	since  time.Time
	err    error
}

func (f *fakeOrders) ListPaidOrders(_ context.Context, since time.Time) ([]purchasemail.Order, error) {
	f.since = since
	return f.orders, f.err
}

type fakeCoupons struct {
	reject   map[string]bool
	err      error
	created  []recovery.Coupon
	deleted  []int64
	onCreate func()
}

func (f *fakeCoupons) CreateCoupon(_ context.Context, c recovery.Coupon) (int64, error) {
	if f.onCreate != nil {
		f.onCreate()
	}
	if f.reject[c.Code] {
		return 0, recovery.ErrCouponCodeRejected
	}
	if f.err != nil {
		return 0, f.err
	}
	f.created = append(f.created, c)
	return int64(900 + len(f.created)), nil
}

func (f *fakeCoupons) DeleteCoupon(_ context.Context, id int64) error {
	f.deleted = append(f.deleted, id)
	return nil
}

type fakeMailer struct {
	sent   []ports.OutgoingMail
	err    error
	onSend func()
}

func (f *fakeMailer) Send(_ context.Context, m ports.OutgoingMail) (string, error) {
	if f.onSend != nil {
		f.onSend()
	}
	if f.err != nil {
		return "", f.err
	}
	f.sent = append(f.sent, m)
	return "re_1", nil
}

type fakeVerifier struct {
	identity string
	err      error
	got      []registryapp.ApprovalRequest
}

func (f *fakeVerifier) Verify(_ context.Context, r registryapp.ApprovalRequest) (string, error) {
	f.got = append(f.got, r)
	return f.identity, f.err
}

type fakeLinks struct{}

func (fakeLinks) PurchaseUnsubscribe(id int64) string {
	return "https://srv/baja-compra?t=" + string(rune('0'+id%10))
}
