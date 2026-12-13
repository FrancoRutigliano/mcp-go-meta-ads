package store

import (
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func intPtr(i int) *int { return &i }

func TestParseAmount(t *testing.T) {
	cases := []struct {
		in      string
		cents   int64
		wantErr bool
	}{
		{"58900.00", 5890000, false},
		{"18280", 1828000, false},
		{"0.5", 50, false},
		{"12.345", 1234, false},
		{"", 0, true},
		{"-3.00", 0, true},
		{"abc", 0, true},
	}
	for _, c := range cases {
		got, err := ParseAmount(c.in)
		if (err != nil) != c.wantErr {
			t.Fatalf("ParseAmount(%q) err = %v, wantErr %v", c.in, err, c.wantErr)
		}
		if err == nil && got.Cents != c.cents {
			t.Fatalf("ParseAmount(%q) = %d, want %d", c.in, got.Cents, c.cents)
		}
	}
}

func TestProductInStock(t *testing.T) {
	cases := []struct {
		name string
		vs   []Variant
		want bool
	}{
		{"sin variantes", nil, false},
		{"todas en cero", []Variant{{Stock: intPtr(0)}, {Stock: intPtr(0)}}, false},
		{"una con stock", []Variant{{Stock: intPtr(0)}, {Stock: intPtr(2)}}, true},
		{"stock infinito", []Variant{{Stock: nil}}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := (Product{Variants: c.vs}).InStock(); got != c.want {
				t.Fatalf("InStock = %v, want %v", got, c.want)
			}
		})
	}
}

func TestOrderIsSale(t *testing.T) {
	cases := []struct {
		status, payment string
		want            bool
	}{
		{"open", "paid", true},
		{"closed", "paid", true},
		{"cancelled", "paid", false},
		{"open", "pending", false},
		{"cancelled", "refunded", false},
	}
	for _, c := range cases {
		if got := (Order{Status: c.status, PaymentStatus: c.payment}).IsSale(); got != c.want {
			t.Fatalf("IsSale(%s,%s) = %v, want %v", c.status, c.payment, got, c.want)
		}
	}
}

func TestOriginFromLanding(t *testing.T) {
	cases := []struct {
		landing string
		utm     map[string]string
		want    string
	}{
		{"https://www.mashats.com.ar/?fbclid=abc", nil, OriginMeta},
		{"https://www.mashats.com.ar/", map[string]string{"utm_source": "Instagram"}, OriginMeta},
		{"https://www.mashats.com.ar/", map[string]string{"utm_source": "google"}, "google"},
		{"https://www.mashats.com.ar/", map[string]string{"utm_source": "fb_ads"}, OriginMeta},
		{"https://www.mashats.com.ar/", map[string]string{"utm_source": "signup"}, "signup"},
		{"https://www.mashats.com.ar/", map[string]string{"utm_source": "digital"}, "digital"},
		{"https://www.mashats.com.ar/?gclid=x", nil, "google"},
		{"https://www.mashats.com.ar/", nil, OriginUnknown},
		{"", nil, OriginUnknown},
	}
	for _, c := range cases {
		if got := Origin(c.landing, c.utm); got != c.want {
			t.Fatalf("Origin(%q,%v) = %q, want %q", c.landing, c.utm, got, c.want)
		}
	}
}

func TestStripQuery(t *testing.T) {
	if got := StripQuery("https://www.mashats.com.ar/productos/gorra?fbclid=abc&x=1"); got != "https://www.mashats.com.ar/productos/gorra" {
		t.Fatalf("StripQuery = %q", got)
	}
	if got := StripQuery(""); got != "" {
		t.Fatalf("StripQuery vacío = %q", got)
	}
}

func money(p float64) domain.Money { return domain.MoneyFromPesos(p) }

func TestSummarize(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	orders := []Order{
		{ID: 1, Status: "closed", PaymentStatus: "paid", Total: money(30000), CreatedAt: now, Origin: OriginMeta,
			Items: []OrderItem{{ProductID: 10, Name: "Gorra", Quantity: 2, Price: money(10000)}, {ProductID: 20, Name: "Piluso", Quantity: 1, Price: money(10000)}}},
		{ID: 2, Status: "open", PaymentStatus: "paid", Total: money(10000), CreatedAt: now, Origin: OriginUnknown,
			Items: []OrderItem{{ProductID: 20, Name: "Piluso", Quantity: 1, Price: money(10000)}}},
		{ID: 3, Status: "cancelled", PaymentStatus: "refunded", Total: money(99000), CreatedAt: now,
			Items: []OrderItem{{ProductID: 30, Name: "Boina", Quantity: 9, Price: money(11000)}}},
	}

	s := Summarize(orders, 10)

	if s.Orders != 2 || s.Revenue.Cents != money(40000).Cents {
		t.Fatalf("pedidos/facturación = %d/%d", s.Orders, s.Revenue.Cents)
	}
	if s.AvgTicket.Cents != money(20000).Cents {
		t.Fatalf("ticket promedio = %d", s.AvgTicket.Cents)
	}
	if s.ExcludedOrders != 1 {
		t.Fatalf("excluidos = %d", s.ExcludedOrders)
	}
	if s.MetaOrders != 1 || s.MetaRevenue.Cents != money(30000).Cents {
		t.Fatalf("meta = %d/%d", s.MetaOrders, s.MetaRevenue.Cents)
	}
	if len(s.TopByUnits) != 2 || s.TopByUnits[0].ProductID != 10 || s.TopByUnits[0].Units != 2 {
		t.Fatalf("top por unidades = %+v", s.TopByUnits)
	}
	if s.TopByRevenue[0].ProductID != 10 || s.TopByRevenue[0].Revenue.Cents != money(20000).Cents {
		t.Fatalf("top por facturación = %+v", s.TopByRevenue)
	}
	if s.TopByRevenue[1].ProductID != 20 || s.TopByRevenue[1].Revenue.Cents != money(20000).Cents {
		t.Fatalf("empate resuelto por id: %+v", s.TopByRevenue)
	}
}

func TestSummarizeEmptyAndLimit(t *testing.T) {
	s := Summarize(nil, 10)
	if s.Orders != 0 || !s.AvgTicket.IsZero() || len(s.TopByUnits) != 0 {
		t.Fatalf("vacío = %+v", s)
	}
	var orders []Order
	for i := int64(1); i <= 12; i++ {
		orders = append(orders, Order{Status: "closed", PaymentStatus: "paid", Total: money(1),
			Items: []OrderItem{{ProductID: i, Quantity: 1, Price: money(1)}}})
	}
	if got := len(Summarize(orders, 10).TopByUnits); got != 10 {
		t.Fatalf("top limitado = %d", got)
	}
}

func TestSellable(t *testing.T) {
	in := []Variant{{Stock: intPtr(1)}}
	if !(Product{Published: true, Variants: in}).Sellable() || (Product{Published: false, Variants: in}).Sellable() {
		t.Fatal("un producto oculto no se puede promocionar")
	}
}
