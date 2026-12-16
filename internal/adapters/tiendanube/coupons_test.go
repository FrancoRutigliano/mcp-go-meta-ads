package tiendanube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

func TestCreateCoupon_SingleUsePercentageWithDates(t *testing.T) {
	var body map[string]any
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/123/coupons" {
			t.Errorf("pedido = %s %s", r.Method, r.URL)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"id":32967,"code":"MARIA10","type":"percentage","value":"10.00","max_uses":1}`)
	})
	from := time.Date(2026, 12, 16, 22, 0, 0, 0, time.FixedZone("ART", -3*3600))

	id, err := c.CreateCoupon(context.Background(), recovery.NewCoupon("MARIA10", 10, from))

	if err != nil || id != 32967 {
		t.Fatalf("id = %d, err = %v", id, err)
	}
	want := map[string]any{
		"code": "MARIA10", "type": "percentage", "value": "10.00", "max_uses": float64(1),
		"start_date": "2026-12-16", "end_date": "2026-12-23", "includes_shipping": false,
		"first_consumer_purchase": false, "combines_with_other_discounts": false, "only_cheapest_shipping": false,
	}
	for k, v := range want {
		if body[k] != v {
			t.Errorf("%s = %v, quería %v", k, body[k], v)
		}
	}
}

func TestCreateCoupon_TakenCodeIsInvalidInputWithTheFieldError(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		fmt.Fprint(w, `{"code":["The code has already been taken."],"message":"Unprocessable Entity","description":"Validation error"}`)
	})

	_, err := c.CreateCoupon(context.Background(), recovery.NewCoupon("MARIA10", 10, time.Now()))

	if domain.KindOf(err) != domain.KindInvalidInput || !errors.Is(err, recovery.ErrCouponCodeRejected) ||
		!strings.Contains(err.Error(), "code: The code has already been taken.") {
		t.Fatalf("err = %v", err)
	}
}

func TestCreateCoupon_OtherValidationErrorIsNotACodeRejection(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		fmt.Fprint(w, `{"end_date":["The end date must be a date after start date."],"message":"Unprocessable Entity"}`)
	})

	_, err := c.CreateCoupon(context.Background(), recovery.NewCoupon("MARIA10", 10, time.Now()))

	if domain.KindOf(err) != domain.KindInvalidInput || errors.Is(err, recovery.ErrCouponCodeRejected) {
		t.Fatalf("err = %v", err)
	}
}

func TestCreateCoupon_WithoutIDIsUpstreamError(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{}`)
	})
	if _, err := c.CreateCoupon(context.Background(), recovery.NewCoupon("ANA10", 10, time.Now())); domain.KindOf(err) != domain.KindUpstream {
		t.Fatalf("err = %v", err)
	}
}

func TestDeleteCoupon_AcceptsEmptyAndJSONBodies(t *testing.T) {
	for status, reply := range map[int]string{http.StatusOK: `{}`, http.StatusNoContent: ``} {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodDelete || r.URL.Path != "/123/coupons/32967" || r.ContentLength > 0 {
				t.Errorf("pedido = %s %s (%d bytes)", r.Method, r.URL, r.ContentLength)
			}
			w.WriteHeader(status)
			fmt.Fprint(w, reply)
		})
		if err := c.DeleteCoupon(context.Background(), 32967); err != nil {
			t.Errorf("respuesta %q: %v", reply, err)
		}
	}
}
