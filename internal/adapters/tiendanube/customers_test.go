package tiendanube

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func TestListCustomersAsksOnlyStoredFields(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/123/customers" || q.Get("fields") != customerFields {
			t.Errorf("url = %s", r.URL)
		}
		if q.Get("page") != "1" {
			fmt.Fprint(w, "[]")
			return
		}
		fmt.Fprint(w, `[{"id":7,"name":"Ana","email":"ana@x.com","accepts_marketing":true,"created_at":"2025-01-02T10:00:00+0000","phone":"no se lee"},
{"id":8,"name":"Beto","email":"","accepts_marketing":false,"created_at":""}]`)
	})
	got, err := c.ListCustomers(context.Background())
	if err != nil || len(got) != 2 {
		t.Fatalf("clientes = %+v, err = %v", got, err)
	}
	if got[0].ID != 7 || got[0].Email != "ana@x.com" || !got[0].AcceptsMarketing ||
		!got[0].CreatedAt.Equal(time.Date(2025, 1, 2, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("ana = %+v", got[0])
	}
	if !got[1].CreatedAt.IsZero() {
		t.Fatalf("beto = %+v", got[1])
	}
}

func TestListCustomersBadDateIsUpstream(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":7,"created_at":"ayer"}]`)
	})
	if _, err := c.ListCustomers(context.Background()); domain.KindOf(err) != domain.KindUpstream {
		t.Fatalf("err = %v", err)
	}
}

func TestListPurchasesKeepsPaidOrdersWithCustomer(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/123/orders" || q.Get("payment_status") != "paid" || q.Get("fields") != purchaseFields {
			t.Errorf("url = %s", r.URL)
		}
		if q.Get("page") != "1" {
			fmt.Fprint(w, "[]")
			return
		}
		fmt.Fprint(w, `[
{"id":1,"status":"closed","payment_status":"paid","paid_at":"2026-12-01T10:00:00+0000","total":"1500.50","customer":{"id":7,"email":"no se lee"}},
{"id":2,"status":"cancelled","payment_status":"paid","paid_at":"2026-12-01T10:00:00+0000","total":"1","customer":{"id":7}},
{"id":3,"status":"open","payment_status":"refunded","paid_at":"2026-12-01T10:00:00+0000","total":"1","customer":{"id":7}},
{"id":4,"status":"open","payment_status":"paid","paid_at":"2026-12-01T10:00:00+0000","total":"1","customer":null}]`)
	})
	got, err := c.ListPurchases(context.Background())
	if err != nil || len(got) != 1 {
		t.Fatalf("compras = %+v, err = %v", got, err)
	}
	if got[0].CustomerID != 7 || got[0].OrderID != 1 || got[0].Total.Cents != 150050 ||
		!got[0].PaidAt.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("compra = %+v", got[0])
	}
}

func TestListPurchasesBadAmountIsUpstream(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":1,"payment_status":"paid","total":"mucho","customer":{"id":7}}]`)
	})
	if _, err := c.ListPurchases(context.Background()); domain.KindOf(err) != domain.KindUpstream {
		t.Fatalf("err = %v", err)
	}
}

func TestSyncPagesRetryRateLimit(t *testing.T) {
	var calls int
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls <= 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		fmt.Fprint(w, `[{"id":7,"name":"Ana"}]`)
	})
	c.retryWait = time.Millisecond
	got, err := c.ListCustomers(context.Background())
	if err != nil || len(got) != 1 || calls != 3 {
		t.Fatalf("clientes = %d, llamadas = %d, err = %v", len(got), calls, err)
	}
}

func TestSyncPagesGiveUpAfterRetries(t *testing.T) {
	var calls int
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusTooManyRequests)
	})
	c.retryWait = time.Millisecond
	_, err := c.ListCustomers(context.Background())
	if domain.KindOf(err) != domain.KindRateLimited || calls != syncRetries+1 {
		t.Fatalf("err = %v, llamadas = %d", err, calls)
	}
}

func TestSyncPagesStopWhenCancelledWhileWaiting(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})
	c.retryWait = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(10 * time.Millisecond); cancel() }()
	if _, err := c.ListCustomers(ctx); err == nil {
		t.Fatal("cancelar durante la espera tenía que cortar")
	}
}
