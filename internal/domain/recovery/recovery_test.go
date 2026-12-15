package recovery

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

var now = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

func pesos(p int64) domain.Money { return domain.Money{Cents: p * 100} }

func cart(id int64, total int64, items ...Item) Checkout {
	return Checkout{ID: id, ContactEmail: "ana@example.com", ContactName: "Ana", Items: items, Total: pesos(total),
		RecoveryURL: "https://www.mashats.com.ar/checkout/v3/proxy/1/abc", CreatedAt: now.Add(-time.Hour)}
}

func TestSummarize_TotalsAverageAndTopProductsByCartsThenUnits(t *testing.T) {
	boina := Item{ProductID: 1, Name: "Boina", Quantity: 1, Price: pesos(20000)}
	aros := Item{ProductID: 2, Name: "Aros", Quantity: 3, Price: pesos(10000)}
	cs := []Checkout{cart(1, 20000, boina), cart(2, 50000, boina, aros), cart(3, 30000, aros)}
	cs[0].Items = append(cs[0].Items, boina) // la misma boina dos veces en un carrito cuenta un carrito

	s := Summarize(cs)

	if s.Count != 3 || s.Total != pesos(100000) || s.Average.Cents != 3333333 {
		t.Fatalf("resumen = %+v", s)
	}
	if len(s.TopProducts) != 2 || s.TopProducts[0].Name != "Aros" || s.TopProducts[0].Units != 6 || s.TopProducts[1].Name != "Boina" || s.TopProducts[1].Carts != 2 || s.TopProducts[1].Units != 3 {
		t.Fatalf("productos = %+v", s.TopProducts)
	}
}

func TestSummarize_EmptyHasNoAverage(t *testing.T) {
	if s := Summarize(nil); s.Count != 0 || !s.Average.IsZero() || len(s.TopProducts) != 0 {
		t.Fatalf("resumen vacío = %+v", s)
	}
}

func TestRecoverable(t *testing.T) {
	done := now
	cases := map[string]struct {
		c    Checkout
		want bool
	}{
		"abierto con mail": {cart(1, 1), true},
		"completado":       {func() Checkout { c := cart(1, 1); c.CompletedAt = &done; return c }(), false},
		"sin mail":         {func() Checkout { c := cart(1, 1); c.ContactEmail = ""; return c }(), false},
		"de 31 días":       {func() Checkout { c := cart(1, 1); c.CreatedAt = now.AddDate(0, 0, -31); return c }(), false},
	}
	for name, tc := range cases {
		if got := tc.c.Recoverable(now); got != tc.want {
			t.Errorf("%s: Recoverable = %v", name, got)
		}
	}
}

func TestDraftValidate(t *testing.T) {
	c := cart(9, 1)
	ok := Draft{CheckoutID: 9, Subject: "Te guardamos tu boina", Body: "Hola Ana, volvé: " + c.RecoveryURL}
	if err := ok.Validate(c); err != nil {
		t.Fatalf("válido: %v", err)
	}
	bad := map[string]Draft{
		"sin asunto":       {CheckoutID: 9, Body: ok.Body},
		"asunto con salto": {CheckoutID: 9, Subject: "a\nb", Body: ok.Body},
		"asunto largo":     {CheckoutID: 9, Subject: strings.Repeat("a", 151), Body: ok.Body},
		"sin cuerpo":       {CheckoutID: 9, Subject: "x"},
		"cupón negativo":   {CheckoutID: 9, Subject: "x", Body: ok.Body, CouponID: -1},
		"sin carrito":      {Subject: "x", Body: ok.Body},
	}
	for name, d := range bad {
		if err := d.Validate(c); !errors.Is(err, ErrInvalidDraft) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestDraftNormalize(t *testing.T) {
	d := Draft{Subject: "  Hola ", Body: " a\r\nb \n"}.Normalize()
	if d.Subject != "Hola" || d.Body != "a\nb" {
		t.Fatalf("normalizado = %q / %q", d.Subject, d.Body)
	}
}

func TestNormalizeAddress(t *testing.T) {
	cases := map[string]string{" Ana@Example.COM ": "ana@example.com", "no-es-mail": "", "Ana <a@b.com>": ""}
	for in, want := range cases {
		if got := NormalizeAddress(in); got != want {
			t.Errorf("NormalizeAddress(%q) = %q", in, got)
		}
	}
}

func TestStatusBlocks_OnlyFailedAndExpiredAllowAnother(t *testing.T) {
	for _, s := range []Status{StatusPending, StatusSending, StatusSent, StatusUncertain, StatusSkipped} {
		if !s.Blocks() {
			t.Errorf("%s debería impedir otro mail", s)
		}
	}
	for _, s := range []Status{StatusFailed, StatusExpired} {
		if s.Blocks() {
			t.Errorf("%s no debería impedir otro mail", s)
		}
	}
}

func TestNewEmailAndExpiry(t *testing.T) {
	c := cart(9, 29900, Item{ProductID: 1, Name: "Aros Flor rojo", Quantity: 1})
	c.ContactEmail = "Ana@Example.com"
	e := NewEmail(c, Draft{CheckoutID: 9, Subject: "s", Body: "b", CouponID: 7}, now)
	if e.To != "ana@example.com" || e.Status != StatusPending || e.CheckoutTotal != 2990000 || e.Items[0].Name != "Aros Flor rojo" || e.ProductNames()[0] != "Aros Flor rojo" || e.CouponID != 7 {
		t.Fatalf("mail = %+v", e)
	}
	if e.Expired(now.Add(47*time.Hour)) || !e.Expired(now.Add(48*time.Hour)) {
		t.Fatal("la propuesta vence a las 48 horas")
	}
}

func TestDraftValidate_LinkGoesInTheButtonNotTheBody(t *testing.T) {
	c := cart(9, 1)
	if err := (Draft{CheckoutID: 9, Subject: "x", Body: "Hola Ana"}).Validate(c); err != nil {
		t.Fatalf("sin link en el cuerpo: %v", err)
	}
	c.RecoveryURL = ""
	if err := (Draft{CheckoutID: 9, Subject: "x", Body: "Hola Ana"}).Validate(c); !errors.Is(err, ErrNotRecoverable) {
		t.Fatalf("carrito sin link: err = %v", err)
	}
}

func TestItemLabel_AddsTheVariant(t *testing.T) {
	if got := (Item{Name: "Boina", Variant: "M / Negro"}).Label(); got != "Boina (M / Negro)" {
		t.Errorf("con variante = %q", got)
	}
	if got := (Item{Name: "Boina"}).Label(); got != "Boina" {
		t.Errorf("sin variante = %q", got)
	}
}
