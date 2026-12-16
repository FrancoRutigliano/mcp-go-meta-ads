package customer

import (
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

var (
	t0  = time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	ars = func(p int64) domain.Money { return domain.Money{Cents: p * 100} }
)

func TestSummarizeJoinsPaidOrdersAndSkipsRedacted(t *testing.T) {
	customers := []Customer{
		{ID: 1, Name: " Ana Pérez ", Email: " ANA@x.com ", AcceptsMarketing: true, CreatedAt: t0},
		{ID: 2, Name: "Beto", Email: "beto@x.com", CreatedAt: t0},
		{ID: 3, Name: "Borrada", Email: "b@x.com", CreatedAt: t0},
		{ID: 1, Name: "Ana repetida", CreatedAt: t0},
	}
	purchases := []Purchase{
		{CustomerID: 1, OrderID: 10, PaidAt: t0.AddDate(0, 0, -40), Total: ars(1000)},
		{CustomerID: 1, OrderID: 11, PaidAt: t0.AddDate(0, 0, -5), Total: ars(500)},
		{CustomerID: 1, OrderID: 11, PaidAt: t0.AddDate(0, 0, -5), Total: ars(500)}, // repetido entre páginas
		{CustomerID: 3, OrderID: 12, PaidAt: t0, Total: ars(9)},
		{CustomerID: 99, OrderID: 13, PaidAt: t0, Total: ars(9)}, // sin cliente: compra como invitado
	}
	got := Summarize(customers, purchases, map[int64]bool{3: true})

	if len(got) != 2 {
		t.Fatalf("records = %d, want 2", len(got))
	}
	ana := got[0]
	if ana.ID != 1 || ana.Name != "Ana Pérez" || ana.Email != "ana@x.com" || !ana.AcceptsMarketing {
		t.Fatalf("ana = %+v", ana)
	}
	if ana.PaidOrders != 2 || ana.Spent != ars(1500) {
		t.Fatalf("ana compras = %d %v", ana.PaidOrders, ana.Spent)
	}
	if !ana.FirstPaidAt.Equal(t0.AddDate(0, 0, -40)) || !ana.LastPaidAt.Equal(t0.AddDate(0, 0, -5)) {
		t.Fatalf("ana fechas = %v %v", ana.FirstPaidAt, ana.LastPaidAt)
	}
	beto := got[1]
	if beto.PaidOrders != 0 || !beto.Spent.IsZero() || beto.FirstPaidAt != nil || beto.LastPaidAt != nil {
		t.Fatalf("beto = %+v", beto)
	}
}

func TestSummarizeWithoutPaidDateAndDirtyText(t *testing.T) {
	customers := []Customer{{ID: 1, Name: "An\x00a ", Email: " A\x00@x.com"}}
	purchases := []Purchase{
		{CustomerID: 1, OrderID: 1, Total: ars(100)}, // pagado sin fecha
		{CustomerID: 1, OrderID: 2, PaidAt: t0, Total: domain.Money{Cents: -5}},
	}
	got := Summarize(customers, purchases, nil)[0]
	if got.Name != "Ana" || got.Email != "a@x.com" {
		t.Fatalf("texto = %q %q", got.Name, got.Email)
	}
	if got.PaidOrders != 2 || got.Spent != ars(100) {
		t.Fatalf("compras = %d %v", got.PaidOrders, got.Spent)
	}
	if got.FirstPaidAt == nil || !got.FirstPaidAt.Equal(t0) || !got.LastPaidAt.Equal(t0) {
		t.Fatalf("fechas = %v %v", got.FirstPaidAt, got.LastPaidAt)
	}
	only := Summarize(customers, purchases[:1], nil)[0]
	if only.PaidOrders != 1 || only.FirstPaidAt != nil || only.LastPaidAt != nil {
		t.Fatalf("sin fecha no se inventa una: %+v", only)
	}
}

func TestCheckShrink(t *testing.T) {
	cases := []struct {
		name      string
		prev, now int
		wantErr   bool
	}{
		{"primera vez", 0, 10, false},
		{"igual", 100, 100, false},
		{"baja chica", 100, 60, false},
		{"baja de más de la mitad", 100, 49, true},
		{"vacío con datos previos", 100, 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := CheckShrink(c.prev, c.now)
			if (err != nil) != c.wantErr || (err != nil && !errors.Is(err, ErrSuspiciousShrink)) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestFilterValidate(t *testing.T) {
	ok := []Filter{
		{},
		{MinOrders: ptr(2), Limit: 20},
		{MaxOrders: ptr(0)},
		{BoughtWithinDays: ptr(30), NotBoughtInDays: ptr(10)},
	}
	for _, f := range ok {
		if err := f.Validate(); err != nil {
			t.Fatalf("%+v: %v", f, err)
		}
	}
	bad := []Filter{
		{MinOrders: ptr(-1)},
		{MinOrders: ptr(3), MaxOrders: ptr(2)},
		{BoughtWithinDays: ptr(0)},
		{NotBoughtInDays: ptr(MaxDays + 1)},
		{BoughtWithinDays: ptr(10), NotBoughtInDays: ptr(10)},
		{Limit: -1},
		{Limit: MaxExamples + 1},
		{MaxOrders: ptr(0), BoughtWithinDays: ptr(5)},
	}
	for _, f := range bad {
		if err := f.Validate(); err == nil {
			t.Fatalf("%+v: sin error", f)
		}
	}
}

func TestDueAtNightInArgentina(t *testing.T) {
	art := time.FixedZone("ART", -3*3600)
	at := func(day, hour, min int) time.Time { return time.Date(2026, 12, day, hour, min, 0, 0, art) }
	cases := []struct {
		name     string
		lastOK   time.Time
		now      time.Time
		expected bool
	}{
		{"nunca corrió", time.Time{}, at(16, 15, 0), true},
		{"corrió hoy a la madrugada", at(16, 4, 5), at(16, 15, 0), false},
		{"corrió ayer a la tarde y ya pasaron las 4", at(15, 18, 0), at(16, 4, 1), true},
		{"corrió ayer a la tarde y todavía no son las 4", at(15, 18, 0), at(16, 3, 59), false},
		{"corrió anteayer", at(14, 4, 0), at(16, 2, 0), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Due(c.lastOK, c.now); got != c.expected {
				t.Fatalf("Due = %v", got)
			}
		})
	}
}

func TestFirstName(t *testing.T) {
	cases := map[string]string{"Ana Pérez": "Ana", "  beto  ": "Beto", "": "", "MARÍA JOSÉ": "María"}
	for in, want := range cases {
		if got := FirstName(in); got != want {
			t.Fatalf("FirstName(%q) = %q, want %q", in, got, want)
		}
	}
}

func ptr(n int) *int { return &n }
