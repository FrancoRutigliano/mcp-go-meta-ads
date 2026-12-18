package campaignapp

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// fakeStore es la base en memoria.
type fakeStore struct {
	mu         sync.Mutex
	campaigns  map[int64]mailcampaign.Campaign
	recipients []mailcampaign.Recipient
	audience   []mailcampaign.Recipient
	health     mailcampaign.Health
	next       int64
	startErr   error
	// startErrAfter guarda y después devuelve error (se cortó la respuesta).
	startErrAfter error
	// stopConflict hace que frenar devuelva conflicto (ya la frenaron).
	stopConflict bool
	tests        []mailcampaign.TestMail
	quota        mailquota.Settings
}

func newFakeStore() *fakeStore {
	return &fakeStore{campaigns: map[int64]mailcampaign.Campaign{},
		quota: mailquota.Defaults(mailquota.InitialCaps{Recovery: 100, Purchase: 30, Campaign: 90})}
}

// setCampaignCap cambia el tope de campañas, como si Franco lo bajara en /cupos.
func (f *fakeStore) setCampaignCap(n int) {
	f.quota = f.quota.WithLimit(mailquota.KindCampaign, mailquota.Limit{Cap: n})
}

// setTestCap cambia el tope de los mails de prueba.
func (f *fakeStore) setTestCap(n int) {
	f.quota = f.quota.WithLimit(mailquota.KindTest, mailquota.Limit{Cap: n})
}

// fakeQuota es el cupo de mails leído del doble de la base.
type fakeQuota struct {
	store *fakeStore
	now   func() time.Time
}

func (q fakeQuota) Kind(_ context.Context, k mailquota.Kind) (mailquota.KindReport, error) {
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

func (f *fakeStore) CreateMailCampaign(_ context.Context, c mailcampaign.Campaign) (mailcampaign.Campaign, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	c.ID = f.next
	f.campaigns[c.ID] = c
	return c, nil
}

func (f *fakeStore) GetMailCampaign(_ context.Context, id int64) (mailcampaign.Campaign, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.campaigns[id]
	if !ok {
		return c, domain.NewError(domain.KindNotFound, "fake", fmt.Errorf("no existe %d", id))
	}
	return c, nil
}

func (f *fakeStore) ListMailCampaigns(_ context.Context, limit int) ([]mailcampaign.Campaign, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []mailcampaign.Campaign
	for id := f.next; id > 0 && len(out) < limit; id-- {
		out = append(out, f.campaigns[id])
	}
	return out, nil
}

func (f *fakeStore) SendingMailCampaigns(_ context.Context) ([]mailcampaign.Campaign, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []mailcampaign.Campaign
	for id := int64(1); id <= f.next; id++ {
		if c := f.campaigns[id]; c.Status == mailcampaign.StatusSending {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeStore) CampaignAudience(context.Context, mailcampaign.Segment, time.Time, time.Time) ([]mailcampaign.Recipient, error) {
	return append([]mailcampaign.Recipient(nil), f.audience...), nil
}

func (f *fakeStore) StartMailCampaign(_ context.Context, c mailcampaign.Campaign, rs []mailcampaign.Recipient) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return f.startErr
	}
	if f.campaigns[c.ID].Status != mailcampaign.StatusPending {
		return registry.ErrConflict
	}
	f.campaigns[c.ID] = c
	for _, r := range rs {
		r.ID, r.CampaignID = int64(len(f.recipients)+1), c.ID
		f.recipients = append(f.recipients, r)
	}
	return f.startErrAfter
}

func (f *fakeStore) StopMailCampaign(_ context.Context, c mailcampaign.Campaign) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopConflict || f.campaigns[c.ID].Status != mailcampaign.StatusSending {
		return registry.ErrConflict
	}
	f.campaigns[c.ID] = c
	for i, r := range f.recipients {
		if r.CampaignID == c.ID && r.Status == mailcampaign.RecipientPending {
			f.recipients[i].Status = mailcampaign.RecipientSkipped
		}
	}
	return nil
}

func (f *fakeStore) FinishMailCampaign(_ context.Context, id int64) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.recipients {
		if r.CampaignID == id && (r.Status == mailcampaign.RecipientPending || r.Status == mailcampaign.RecipientSending) {
			return false, nil
		}
	}
	c := f.campaigns[id]
	if c.Status != mailcampaign.StatusSending {
		return false, nil
	}
	c.Status = mailcampaign.StatusDone
	f.campaigns[id] = c
	return true, nil
}

func (f *fakeStore) ClaimCampaignRecipient(_ context.Context, c mailcampaign.Claim) (mailcampaign.Recipient, bool, error) {
	mine := f.attempts(func(r mailcampaign.Recipient) bool { return r.CampaignID == c.CampaignID && r.Version == c.Label }, c.Gate.Window.Day)
	if !f.admits(c.Gate) || mine >= c.VersionQuota {
		return mailcampaign.Recipient{}, false, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.campaigns[c.CampaignID].Status != mailcampaign.StatusSending {
		return mailcampaign.Recipient{}, false, nil
	}
	for i, r := range f.recipients {
		if r.CampaignID == c.CampaignID && r.Version == c.Label && r.Status == mailcampaign.RecipientPending {
			at := c.At
			f.recipients[i].Status, f.recipients[i].ClaimedAt = mailcampaign.RecipientSending, &at
			return f.recipients[i], true, nil
		}
	}
	return mailcampaign.Recipient{}, false, nil
}

func (f *fakeStore) UpdateCampaignRecipient(_ context.Context, r mailcampaign.Recipient) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.recipients, func(x mailcampaign.Recipient) bool { return x.ID == r.ID })
	if i < 0 || f.recipients[i].Status != mailcampaign.RecipientSending {
		return registry.ErrConflict
	}
	r.ClaimedAt = f.recipients[i].ClaimedAt
	f.recipients[i] = r
	return nil
}

func (f *fakeStore) ReleaseCampaignRecipient(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.recipients, func(x mailcampaign.Recipient) bool { return x.ID == id })
	f.recipients[i].Status, f.recipients[i].ClaimedAt = mailcampaign.RecipientPending, nil
	return nil
}

func (f *fakeStore) MarkStuckCampaignRecipients(context.Context, time.Time) (int, error) {
	return 0, nil
}

func (f *fakeStore) GetCampaignRecipient(_ context.Context, id int64) (mailcampaign.Recipient, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.recipients {
		if r.ID == id {
			return r, nil
		}
	}
	return mailcampaign.Recipient{}, domain.NewError(domain.KindNotFound, "fake", fmt.Errorf("no existe %d", id))
}

func (f *fakeStore) attempts(match func(mailcampaign.Recipient) bool, since time.Time) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.recipients {
		counted := r.Status == mailcampaign.RecipientSending || r.Status == mailcampaign.RecipientSent ||
			r.Status == mailcampaign.RecipientUncertain || r.Status == mailcampaign.RecipientFailed
		if counted && r.ClaimedAt != nil && !r.ClaimedAt.Before(since) && match(r) {
			n++
		}
	}
	return n
}

// usage cuenta lo usado desde since como lo haría la base: los mails de
// campaña y los de prueba.
func (f *fakeStore) usage(since time.Time) mailquota.Usage {
	n := f.attempts(func(mailcampaign.Recipient) bool { return true }, since)
	f.mu.Lock()
	defer f.mu.Unlock()
	day := map[mailquota.Kind]int{mailquota.KindCampaign: n, mailquota.KindTest: f.testMailsSince(since)}
	return mailquota.Usage{Day: day, Month: n + day[mailquota.KindTest]}
}

func (f *fakeStore) admits(g mailquota.Gate) bool {
	return f.quota.Allows(f.usage(g.Window.Day), g.Kind, g.Mails)
}

// testMailsSince son los mails de prueba desde since (con f.mu tomado).
func (f *fakeStore) testMailsSince(since time.Time) int {
	n := 0
	for _, t := range f.tests {
		if !t.CreatedAt.Before(since) {
			n += t.Mails
		}
	}
	return n
}

func (f *fakeStore) ReserveCampaignTest(_ context.Context, t mailcampaign.TestMail, g mailquota.Gate) (mailcampaign.TestMail, bool, error) {
	if !f.admits(g) {
		return mailcampaign.TestMail{}, false, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t.ID = int64(len(f.tests) + 1)
	f.tests = append(f.tests, t)
	return t, true, nil
}

func (f *fakeStore) FinishCampaignTest(_ context.Context, t mailcampaign.TestMail) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, got := range f.tests {
		if got.ID == t.ID && got.Status == mailcampaign.TestSending {
			f.tests[i] = t
			return nil
		}
	}
	return registry.ErrConflict
}

func (f *fakeStore) LatestCampaignTest(_ context.Context, id int64) (mailcampaign.TestMail, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.tests) - 1; i >= 0; i-- {
		if t := f.tests[i]; t.CampaignID == id && t.Status == mailcampaign.TestSent {
			return t, true, nil
		}
	}
	return mailcampaign.TestMail{}, false, nil
}

func (f *fakeStore) CountVersionAttemptsSince(_ context.Context, id int64, label string, since time.Time) (int, error) {
	return f.attempts(func(r mailcampaign.Recipient) bool { return r.CampaignID == id && r.Version == label }, since), nil
}

func (f *fakeStore) CampaignHealth(context.Context, int64) (mailcampaign.Health, error) {
	return f.health, nil
}

func (f *fakeStore) CampaignStats(_ context.Context, id int64) ([]mailcampaign.VersionStats, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	by := map[string]*mailcampaign.VersionStats{}
	var labels []string
	for _, r := range f.recipients {
		if r.CampaignID != id {
			continue
		}
		st := by[r.Version]
		if st == nil {
			st = &mailcampaign.VersionStats{Label: r.Version}
			by[r.Version] = st
			labels = append(labels, r.Version)
		}
		st.Recipients++
		if r.Status == mailcampaign.RecipientSent {
			st.Sent++
		}
	}
	slices.Sort(labels)
	out := make([]mailcampaign.VersionStats, 0, len(labels))
	for _, l := range labels {
		out = append(out, *by[l])
	}
	return out, nil
}

func (f *fakeStore) CampaignSent(_ context.Context, id int64) ([]mailcampaign.Recipient, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []mailcampaign.Recipient
	for _, r := range f.recipients {
		if r.CampaignID == id && r.Status == mailcampaign.RecipientSent {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeStore) byStatus(st mailcampaign.RecipientStatus) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.recipients {
		if r.Status == st {
			n++
		}
	}
	return n
}

var _ ports.MailCampaignStore = (*fakeStore)(nil)

type fakeProducts struct{ products map[int64]store.Product }

func (f *fakeProducts) GetProduct(_ context.Context, id int64) (store.Product, error) {
	p, ok := f.products[id]
	if !ok {
		return store.Product{}, domain.NewError(domain.KindNotFound, "fake", fmt.Errorf("no existe %d", id))
	}
	return p, nil
}

func product(id int64, stock int) store.Product {
	return store.Product{ID: id, Name: "Piluso " + strconv.FormatInt(id, 10), Published: true, ImageURL: "https://cdn/x.jpg",
		URL: "https://www.mashats.com.ar/productos/piluso", Variants: []store.Variant{{ID: 1, Price: domain.Money{Cents: 5_000_000}, Stock: &stock}}}
}

type fakeCoupons struct {
	created []mailcampaign.Coupon
	deleted []int64
	err     error
	uses    int
}

func (f *fakeCoupons) CreateCampaignCoupon(_ context.Context, c mailcampaign.Coupon) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	f.created = append(f.created, c)
	return int64(100 + len(f.created)), nil
}

func (f *fakeCoupons) DeleteCoupon(_ context.Context, id int64) error {
	f.deleted = append(f.deleted, id)
	return nil
}

func (f *fakeCoupons) CouponUses(context.Context, int64) (int, error) { return f.uses, nil }

type fakeOrders struct{ orders []purchasemail.Order }

func (f *fakeOrders) ListPaidOrders(context.Context, time.Time) ([]purchasemail.Order, error) {
	return f.orders, nil
}

type fakeUnsubs struct {
	out map[string]bool
	err error
}

func (f *fakeUnsubs) IsUnsubscribed(_ context.Context, a string) (bool, error) {
	return f.out[a], f.err
}

func (f *fakeUnsubs) Unsubscribe(_ context.Context, a string, _ time.Time) error {
	f.out[a] = true
	return nil
}

type fakeMailer struct {
	sent []ports.OutgoingMail
	err  error
}

func (f *fakeMailer) Send(_ context.Context, m ports.OutgoingMail) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	f.sent = append(f.sent, m)
	return "re_" + strconv.Itoa(len(f.sent)), nil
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

func (fakeLinks) CampaignUnsubscribe(id int64) string {
	return "https://srv/baja-campana?t=" + strconv.FormatInt(id, 10)
}

func (fakeLinks) CampaignTestUnsubscribe(id int64) string {
	return "https://srv/baja-prueba?t=" + strconv.FormatInt(id, 10)
}

func (fakeLinks) CampaignImage(id int64, label, token string) string {
	return "https://srv/img-campana?c=" + strconv.FormatInt(id, 10) + "&v=" + label + "&k=" + token
}

type fakeImage struct {
	contentType string
	data        string
	size        int64 // si es 0, el largo de data
}

// fakeImages es el bucket con las imágenes de los mails.
type fakeImages struct {
	files map[string]fakeImage
	err   error
}

func (f *fakeImages) object(key string) (creative.Object, error) {
	if f.err != nil {
		return creative.Object{}, domain.NewError(domain.KindUpstream, "fake", f.err)
	}
	img, ok := f.files[key]
	if !ok {
		return creative.Object{}, domain.NewError(domain.KindNotFound, "fake", creative.ErrNotFound)
	}
	size := img.size
	if size == 0 {
		size = int64(len(img.data))
	}
	return creative.Object{Key: key, Size: size, ContentType: img.contentType}, nil
}

func (f *fakeImages) Stat(_ context.Context, key string) (creative.Object, error) {
	return f.object(key)
}

func (f *fakeImages) Get(_ context.Context, key string) (io.ReadCloser, creative.Object, error) {
	obj, err := f.object(key)
	if err != nil {
		return nil, obj, err
	}
	return io.NopCloser(strings.NewReader(f.files[key].data)), obj, nil
}
