package customerapp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/customer"
)

var now = time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC) // 12:00 en Argentina

type fakeSource struct {
	customers   []customer.Customer
	purchases   []customer.Purchase
	err         error
	purchaseErr error
	calls       int
}

func (f *fakeSource) ListCustomers(context.Context) ([]customer.Customer, error) {
	f.calls++
	return f.customers, f.err
}

func (f *fakeSource) ListPurchases(context.Context) ([]customer.Purchase, error) {
	return f.purchases, f.purchaseErr
}

type fakeStore struct {
	records   []customer.Record
	redacted  map[int64]bool
	syncs     []customer.Sync
	replaced  int
	err       error
	recordErr error
	redaction *customer.Redaction
	storeGone bool
	filter    customer.Filter
}

func (f *fakeStore) CustomerCount(context.Context) (int, error) { return len(f.records), f.err }
func (f *fakeStore) RedactedCustomerIDs(context.Context) (map[int64]bool, error) {
	return f.redacted, f.err
}

func (f *fakeStore) ReplaceCustomers(_ context.Context, r []customer.Record, _ time.Time) error {
	if f.err != nil {
		return f.err
	}
	f.records, f.replaced = r, f.replaced+1
	return nil
}

func (f *fakeStore) RecordCustomerSync(_ context.Context, s customer.Sync) error {
	if f.recordErr != nil {
		return f.recordErr
	}
	f.syncs = append(f.syncs, s)
	return nil
}

func (f *fakeStore) LastCustomerSync(context.Context) (customer.Sync, bool, error) {
	if len(f.syncs) == 0 {
		return customer.Sync{}, false, nil
	}
	return f.syncs[len(f.syncs)-1], true, nil
}

func (f *fakeStore) LastGoodCustomerSync(context.Context) (customer.Sync, bool, error) {
	for i := len(f.syncs) - 1; i >= 0; i-- {
		if f.syncs[i].OK {
			return f.syncs[i], true, nil
		}
	}
	return customer.Sync{}, false, nil
}

func (f *fakeStore) CustomerOverview(context.Context, time.Time) (customer.Overview, error) {
	return customer.Overview{Customers: len(f.records)}, nil
}

func (f *fakeStore) FindCustomers(_ context.Context, fl customer.Filter, _ time.Time) (customer.Segment, error) {
	f.filter = fl
	return customer.Segment{Customers: 1}, nil
}

func (f *fakeStore) RedactCustomer(_ context.Context, r customer.Redaction, _ time.Time) error {
	f.redaction = &r
	return f.err
}

func (f *fakeStore) RedactStore(context.Context) error {
	f.storeGone = true
	return f.err
}

func newService(src *fakeSource, st *fakeStore) *Service {
	return New(src, st, func() time.Time { return now })
}

func newServiceAt(src *fakeSource, st *fakeStore, clock *time.Time) *Service {
	return New(src, st, func() time.Time { return *clock })
}

func TestSyncReplacesAndRecords(t *testing.T) {
	src := &fakeSource{
		customers: []customer.Customer{{ID: 1, Name: "Ana"}, {ID: 2, Name: "Beto"}, {ID: 3, Name: "Borrada"}},
		purchases: []customer.Purchase{{CustomerID: 1, OrderID: 9, PaidAt: now, Total: domain.Money{Cents: 100}}},
	}
	st := &fakeStore{redacted: map[int64]bool{3: true}}
	run, err := newService(src, st).Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(st.records) != 2 || run.Customers != 2 || run.PaidOrders != 1 || !run.OK {
		t.Fatalf("run = %+v, records = %d", run, len(st.records))
	}
	if len(st.syncs) != 1 || !st.syncs[0].OK {
		t.Fatalf("corridas = %+v", st.syncs)
	}
}

func TestSyncFailureKeepsPreviousCopy(t *testing.T) {
	cases := map[string]struct {
		src *fakeSource
		st  *fakeStore
	}{
		"tiendanube falla con los clientes": {&fakeSource{err: errors.New("429")}, &fakeStore{}},
		"tiendanube falla con los pedidos":  {&fakeSource{purchaseErr: errors.New("500")}, &fakeStore{}},
		"trae menos de la mitad": {
			&fakeSource{customers: []customer.Customer{{ID: 1}}},
			&fakeStore{records: make([]customer.Record, 10)},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			before := len(c.st.records)
			run, err := newService(c.src, c.st).Sync(context.Background())
			if err == nil || run.OK {
				t.Fatalf("tenía que fallar: %+v", run)
			}
			if c.st.replaced != 0 || len(c.st.records) != before {
				t.Fatal("cambió la copia")
			}
			if len(c.st.syncs) != 1 || c.st.syncs[0].OK || c.st.syncs[0].Detail == "" {
				t.Fatalf("corrida = %+v", c.st.syncs)
			}
		})
	}
}

func TestSyncReportsRecordFailure(t *testing.T) {
	st := &fakeStore{recordErr: errors.New("db caída")}
	if _, err := newService(&fakeSource{}, st).Sync(context.Background()); err == nil {
		t.Fatal("sin poder anotar la corrida tenía que avisar")
	}
	st2 := &fakeStore{recordErr: errors.New("db caída")}
	_, err := newService(&fakeSource{err: errors.New("429")}, st2).Sync(context.Background())
	if err == nil || !strings.Contains(err.Error(), "429") || !strings.Contains(err.Error(), "db caída") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunIfDueOncePerDay(t *testing.T) {
	src, st := &fakeSource{customers: []customer.Customer{{ID: 1}}}, &fakeStore{}
	svc := newService(src, st)
	if ran, _, err := svc.RunIfDue(context.Background()); err != nil || !ran {
		t.Fatalf("primera vez: %v %v", ran, err)
	}
	if ran, _, err := svc.RunIfDue(context.Background()); err != nil || ran {
		t.Fatalf("segunda vez el mismo día: %v %v", ran, err)
	}
	if src.calls != 1 {
		t.Fatalf("llamadas = %d", src.calls)
	}
}

func TestRunIfDueRetriesAfterFailureWithBackoff(t *testing.T) {
	src, st := &fakeSource{err: errors.New("429")}, &fakeStore{}
	clock := now
	svc := newServiceAt(src, st, &clock)
	if ran, _, err := svc.RunIfDue(context.Background()); !ran || err == nil {
		t.Fatalf("primera: %v %v", ran, err)
	}
	src.err = nil
	clock = clock.Add(RetryBackoff - time.Minute)
	if ran, _, err := svc.RunIfDue(context.Background()); ran || err != nil {
		t.Fatalf("antes de la espera no reintenta: %v %v", ran, err)
	}
	clock = clock.Add(2 * time.Minute)
	if ran, _, err := svc.RunIfDue(context.Background()); !ran || err != nil {
		t.Fatalf("reintento: %v %v", ran, err)
	}
}

func TestSyncRefusesWhenPurchasesShrink(t *testing.T) {
	src := &fakeSource{customers: []customer.Customer{{ID: 1}, {ID: 2}}}
	st := &fakeStore{records: make([]customer.Record, 2), syncs: []customer.Sync{{OK: true, Customers: 2, PaidOrders: 10}}}
	run, err := newService(src, st).Sync(context.Background())
	if err == nil || run.OK || st.replaced != 0 || !strings.Contains(err.Error(), "compras") {
		t.Fatalf("pedidos vacíos tenían que frenar la copia: %+v %v", run, err)
	}
}

func TestEveryStopsWithContext(t *testing.T) {
	src, st := &fakeSource{}, &fakeStore{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { newService(src, st).Every(ctx, time.Hour); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Every no paró")
	}
}

func TestCustomersValidatesAndReads(t *testing.T) {
	st := &fakeStore{records: make([]customer.Record, 3)}
	svc := newService(&fakeSource{}, st)
	bad := -1
	if _, err := svc.Customers(context.Background(), customer.Filter{MinOrders: &bad}); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("filtro inválido: %v", err)
	}
	_ = st.RecordCustomerSync(context.Background(), customer.Sync{OK: true, Customers: 3})
	_ = st.RecordCustomerSync(context.Background(), customer.Sync{Detail: "429"})
	v, err := svc.Customers(context.Background(), customer.Filter{OnlyMarketing: true})
	if err != nil {
		t.Fatal(err)
	}
	if v.Overview.Customers != 3 || v.Segment.Customers != 1 || !st.filter.OnlyMarketing {
		t.Fatalf("vista = %+v", v)
	}
	if v.LastSync == nil || v.LastSync.OK || v.LastGoodSync == nil || !v.LastGoodSync.OK {
		t.Fatalf("corridas = %+v %+v", v.LastSync, v.LastGoodSync)
	}
}

func TestRedact(t *testing.T) {
	st := &fakeStore{}
	svc := newService(&fakeSource{}, st)
	if err := svc.Redact(context.Background(), customer.Redaction{}); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("sin id: %v", err)
	}
	if err := svc.Redact(context.Background(), customer.Redaction{CustomerID: 5, Email: "a@x.com"}); err != nil || st.redaction.CustomerID != 5 {
		t.Fatalf("borrado: %v %+v", err, st.redaction)
	}
	if err := svc.RedactStore(context.Background()); err != nil || !st.storeGone {
		t.Fatalf("tienda: %v", err)
	}
}

func TestTruncate(t *testing.T) {
	if truncate("ñañaña", 3) != "ñañ" || truncate("ok", 3) != "ok" {
		t.Fatal("truncate")
	}
}
