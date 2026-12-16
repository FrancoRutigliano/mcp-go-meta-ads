package recovery

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestCouponCodes_NameThenInitialThenCartDigits(t *testing.T) {
	cases := map[string]struct {
		name string
		want []string
	}{
		"nombre y apellido":     {"María González", []string{"MARIA10", "MARIAG10", "MARIAG482110"}},
		"sólo nombre":           {"ana", []string{"ANA10", "ANA482110"}},
		"eñe y signos":          {"  Ñandú O'Neil-Pérez ", []string{"NANDU10", "NANDUO10", "NANDUO482110"}},
		"sin nombre":            {"", []string{"CLIENTE10", "CLIENTE482110"}},
		"nombre sin letras":     {"🙂 ...", []string{"CLIENTE10", "CLIENTE482110"}},
		"nombre largo se corta": {"Maximilianoalejandro Paz", []string{"MAXIMILIANOA10", "MAXIMILIANOAP10", "MAXIMILIANOAP482110"}},
	}
	for label, c := range cases {
		if got := CouponCodes(c.name, 9124821, CouponPercent); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, quería %v", label, got, c.want)
		}
	}
}

func TestNewCoupon_SingleDayRangeOfSevenDays(t *testing.T) {
	art := time.FixedZone("ART", -3*3600)
	from := time.Date(2026, 12, 16, 23, 30, 0, 0, art)
	c := NewCoupon("ANA10", CouponPercent, from)
	if c.Code != "ANA10" || c.Percent != 10 || c.StartDate.Format("2006-01-02") != "2026-12-16" || c.EndDate.Format("2006-01-02") != "2026-12-23" {
		t.Fatalf("cupón = %+v", c)
	}
}

func TestDraftValidate_CouponOnlyTenPercentOnCartsOverLimit(t *testing.T) {
	big := cart(9, 100001)
	if err := (Draft{CheckoutID: 9, Subject: "x", Body: "b", CouponPercent: 10}).Validate(big); err != nil {
		t.Fatalf("carrito de más de 100.000 pesos con 10 %%: %v", err)
	}
	bad := map[string]struct {
		c Checkout
		d Draft
	}{
		"justo 100.000":   {cart(9, 100000), Draft{CheckoutID: 9, Subject: "x", Body: "b", CouponPercent: 10}},
		"otro porcentaje": {big, Draft{CheckoutID: 9, Subject: "x", Body: "b", CouponPercent: 20}},
		"negativo":        {big, Draft{CheckoutID: 9, Subject: "x", Body: "b", CouponPercent: -10}},
	}
	for name, b := range bad {
		if err := b.d.Validate(b.c); !errors.Is(err, ErrInvalidDraft) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestEmailCouponCode_PreviewUntilCreated(t *testing.T) {
	e := Email{CheckoutID: 9124821, ContactName: "María González", CouponPercent: 10}
	if got := e.CouponCodePreview(); got != "MARIA10" {
		t.Errorf("antes de crearlo = %q", got)
	}
	e.CouponCode = "MARIAG10"
	if got := e.CouponCodePreview(); got != "MARIAG10" {
		t.Errorf("ya creado = %q", got)
	}
	if got := (Email{ContactName: "Ana"}).CouponCodePreview(); got != "" {
		t.Errorf("sin cupón = %q", got)
	}
}
