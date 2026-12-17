package tiendanube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

func campaignCoupon(kind mailcampaign.OfferKind, percent int) mailcampaign.Coupon {
	return mailcampaign.Coupon{Code: "VERANOB", Kind: kind, Percent: percent,
		Start: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)}
}

func TestCreateCampaignCoupon_Body(t *testing.T) {
	cases := map[string]struct {
		cp   mailcampaign.Coupon
		want map[string]any
	}{
		"descuento": {campaignCoupon(mailcampaign.OfferPercent, 15), map[string]any{
			"type": "percentage", "value": "15.00", "only_cheapest_shipping": false}},
		"envío gratis": {campaignCoupon(mailcampaign.OfferFreeShipping, 0), map[string]any{
			"type": "shipping", "value": nil, "only_cheapest_shipping": true}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var body map[string]any
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(raw, &body)
				w.WriteHeader(http.StatusCreated)
				fmt.Fprint(w, `{"id":77}`)
			})
			id, err := c.CreateCampaignCoupon(context.Background(), tc.cp)
			if err != nil || id != 77 {
				t.Fatalf("id %d err %v", id, err)
			}
			if _, has := body["max_uses"]; has {
				t.Error("el cupón compartido no lleva max_uses")
			}
			base := map[string]any{"code": "VERANOB", "start_date": "2026-12-21", "end_date": "2026-12-27",
				"combines_with_other_discounts": false, "first_consumer_purchase": false}
			for k, v := range base {
				tc.want[k] = v
			}
			for k, v := range tc.want {
				if body[k] != v {
					t.Errorf("%s = %v, quería %v", k, body[k], v)
				}
			}
		})
	}
}

func TestCreateCampaignCoupon_Errors(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		fmt.Fprint(w, `{"code":["has already been taken"]}`)
	})
	_, err := c.CreateCampaignCoupon(context.Background(), campaignCoupon(mailcampaign.OfferPercent, 10))
	if !errors.Is(err, recovery.ErrCouponCodeRejected) {
		t.Fatalf("código tomado: %v", err)
	}
	if _, err := c.CreateCampaignCoupon(context.Background(), campaignCoupon(mailcampaign.OfferNone, 0)); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("sin oferta: %v", err)
	}
	empty := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{}`)
	})
	if _, err := empty.CreateCampaignCoupon(context.Background(), campaignCoupon(mailcampaign.OfferPercent, 10)); domain.KindOf(err) != domain.KindUpstream {
		t.Fatalf("sin id: %v", err)
	}
}

func TestCouponUses(t *testing.T) {
	for body, want := range map[string]int{`{"id":1,"used":4}`: 4, `{"id":1,"used":"2"}`: 2, `{"id":1}`: 0} {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/123/coupons/1" {
				t.Errorf("ruta %s", r.URL.Path)
			}
			fmt.Fprint(w, body)
		})
		if n, err := c.CouponUses(context.Background(), 1); err != nil || n != want {
			t.Errorf("%s: %d %v", body, n, err)
		}
	}
}
