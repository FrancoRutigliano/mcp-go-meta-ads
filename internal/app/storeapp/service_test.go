package storeapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
)

type fakeReader struct {
	products     []store.Product
	productCalls int
	orders       []store.Order
	since, until time.Time
	status       string
	err          error
}

func (f *fakeReader) ListProducts(context.Context) ([]store.Product, error) {
	f.productCalls++
	return f.products, f.err
}

func (f *fakeReader) GetProduct(_ context.Context, id int64) (store.Product, error) {
	if f.err != nil {
		return store.Product{}, f.err
	}
	for _, p := range f.products {
		if p.ID == id {
			return p, nil
		}
	}
	return store.Product{}, domain.NewError(domain.KindNotFound, "test", errors.New("no existe"))
}

func (f *fakeReader) ListOrders(_ context.Context, since, until time.Time, status string) ([]store.Order, error) {
	f.since, f.until, f.status = since, until, status
	return f.orders, f.err
}

func intPtr(i int) *int { return &i }

var ba, _ = time.LoadLocation("America/Argentina/Buenos_Aires")

func catalog() []store.Product {
	return []store.Product{
		{ID: 1, Name: "Gorra", Published: true, Categories: []string{"Gorras"}, Variants: []store.Variant{{Stock: intPtr(2)}}},
		{ID: 2, Name: "Piluso", Categories: []string{"Pilusos"}, Variants: []store.Variant{{Stock: intPtr(0)}}},
		{ID: 3, Name: "Boina", Published: true, Categories: []string{"gorras"}, Variants: []store.Variant{{Stock: nil}}},
		{ID: 4, Name: "Oculto", Published: false, Variants: []store.Variant{{Stock: intPtr(5)}}},
	}
}

func newSvc(r *fakeReader, now *time.Time) *Service {
	return New(r, ba, func() time.Time { return *now })
}

func TestProductsCachesFor15Minutes(t *testing.T) {
	r := &fakeReader{products: catalog()}
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, ba)
	s := newSvc(r, &now)
	ctx := context.Background()

	if _, err := s.Products(ctx, "", false); err != nil {
		t.Fatal(err)
	}
	now = now.Add(14 * time.Minute)
	_, _ = s.Products(ctx, "", false)
	if r.productCalls != 1 {
		t.Fatalf("llamadas antes de vencer = %d", r.productCalls)
	}
	now = now.Add(2 * time.Minute)
	_, _ = s.Products(ctx, "", false)
	if r.productCalls != 2 {
		t.Fatalf("llamadas después de vencer = %d", r.productCalls)
	}
}

func TestProductsDoesNotCacheErrors(t *testing.T) {
	r := &fakeReader{err: errors.New("caída")}
	now := time.Now()
	s := newSvc(r, &now)
	if _, err := s.Products(context.Background(), "", false); err == nil {
		t.Fatal("esperaba error")
	}
	r.err, r.products = nil, catalog()
	ps, err := s.Products(context.Background(), "", false)
	if err != nil || len(ps) != 4 {
		t.Fatalf("ps = %d, err = %v", len(ps), err)
	}
}

func TestProductsFilters(t *testing.T) {
	now := time.Now()
	s := newSvc(&fakeReader{products: catalog()}, &now)
	ps, _ := s.Products(context.Background(), "GORRAS", true)
	if len(ps) != 2 || ps[0].ID != 1 || ps[1].ID != 3 {
		t.Fatalf("filtrados = %+v", ps)
	}
	ps, _ = s.Products(context.Background(), "", true)
	if len(ps) != 3 {
		t.Fatalf("con stock = %d", len(ps))
	}
}

func TestInStockReadsFreshAndFailsClosed(t *testing.T) {
	r := &fakeReader{products: catalog()}
	now := time.Now()
	s := newSvc(r, &now)
	ctx := context.Background()

	cases := []struct {
		id      string
		want    bool
		wantErr bool
	}{
		{"1", true, false},
		{"2", false, false},
		{"3", true, false},
		{"4", false, false},
		{"99", false, false},
		{"abc", false, true},
		{"-1", false, true},
	}
	for _, c := range cases {
		got, err := s.InStock(ctx, c.id)
		if (err != nil) != c.wantErr || got != c.want {
			t.Fatalf("InStock(%s) = %v, %v", c.id, got, err)
		}
	}
	if r.productCalls != 0 {
		t.Fatal("InStock no debe usar la caché del catálogo")
	}
	r.err = errors.New("caída")
	if ok, err := s.InStock(ctx, "1"); ok || err == nil {
		t.Fatal("una caída de Tiendanube tiene que fallar cerrado")
	}
}

func TestParseRange(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, ba)
	s := newSvc(&fakeReader{}, &now)
	cases := []struct {
		since, until string
		wantErr      bool
	}{
		{"2026-11-01", "2026-11-30", false},
		{"2026-11-30", "2026-11-01", true},
		{"2026-13-01", "2026-12-01", true},
		{"2025-01-01", "2026-12-01", true},
		{"", "2026-12-01", true},
	}
	for _, c := range cases {
		_, _, err := s.ParseRange(c.since, c.until)
		if (err != nil) != c.wantErr {
			t.Fatalf("ParseRange(%s,%s) err = %v", c.since, c.until, err)
		}
		if err != nil && domain.KindOf(err) != domain.KindInvalidInput {
			t.Fatalf("kind = %v", domain.KindOf(err))
		}
	}
	since, until, _ := s.ParseRange("2026-11-01", "2026-11-30")
	if !since.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, ba)) || !until.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, ba).Add(-time.Second)) {
		t.Fatalf("rango = %v .. %v", since, until)
	}
}

func TestOrdersAndSummary(t *testing.T) {
	r := &fakeReader{orders: []store.Order{
		{Status: "closed", PaymentStatus: "paid", Total: domain.MoneyFromPesos(1000),
			Items: []store.OrderItem{{ProductID: 1, Quantity: 1, Price: domain.MoneyFromPesos(1000)}}},
	}}
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, ba)
	s := newSvc(r, &now)
	ctx := context.Background()

	if _, err := s.Orders(ctx, "2026-11-01", "2026-11-30", "raro"); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("estado inválido: %v", err)
	}
	os, err := s.Orders(ctx, "2026-11-01", "2026-11-30", "")
	if err != nil || len(os) != 1 || r.status != "any" {
		t.Fatalf("os = %d, status = %q, err = %v", len(os), r.status, err)
	}
	sum, err := s.SalesSummary(ctx, "2026-11-01", "2026-11-30")
	if err != nil || sum.Orders != 1 || sum.Revenue.Cents != 100000 || r.status != "any" {
		t.Fatalf("sum = %+v err = %v", sum, err)
	}
	if _, err := s.SalesSummary(ctx, "x", "y"); err == nil {
		t.Fatal("esperaba error de fechas")
	}
	r.err = errors.New("caída")
	if _, err := s.SalesSummary(ctx, "2026-11-01", "2026-11-30"); err == nil {
		t.Fatal("esperaba error de lectura")
	}
}

func TestProductCosts(t *testing.T) {
	cost := domain.MoneyFromPesos(400)
	r := &fakeReader{products: []store.Product{
		{ID: 1, Name: "Gorra", Variants: []store.Variant{{ID: 7, Price: domain.MoneyFromPesos(1000), Cost: &cost}, {ID: 8, Price: domain.MoneyFromPesos(1000)}}},
	}}
	now := time.Now()
	s := newSvc(r, &now)
	costs, err := s.ProductCosts(context.Background())
	if err != nil || len(costs) != 2 {
		t.Fatalf("costs = %+v err = %v", costs, err)
	}
	if costs[0].Cost == nil || costs[0].Cost.Cents != 40000 || costs[1].Cost != nil {
		t.Fatalf("costos = %+v", costs)
	}
	r.err = errors.New("caída")
	s2 := newSvc(r, &now)
	if _, err := s2.ProductCosts(context.Background()); err == nil {
		t.Fatal("esperaba error")
	}
}

func TestProduct(t *testing.T) {
	now := time.Now()
	s := newSvc(&fakeReader{products: catalog()}, &now)
	p, err := s.Product(context.Background(), 2)
	if err != nil || p.Name != "Piluso" {
		t.Fatalf("p = %+v err = %v", p, err)
	}
	if _, err := s.Product(context.Background(), 0); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("id 0: %v", err)
	}
}
