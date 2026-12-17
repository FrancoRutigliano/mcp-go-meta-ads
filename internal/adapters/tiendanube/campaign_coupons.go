package tiendanube

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// campaignCouponRequest es el cupón de una mitad de una campaña de mail
// (DECISIONES.md #62): un código para todos, sin max_uses (usos sin límite),
// sin sumarse a otros descuentos. El envío gratis cubre sólo el envío más
// barato, para acotar lo que cuesta.
type campaignCouponRequest struct {
	Code                 string `json:"code"`
	Type                 string `json:"type"`
	Value                string `json:"value,omitempty"`
	StartDate            string `json:"start_date"`
	EndDate              string `json:"end_date"`
	IncludesShipping     bool   `json:"includes_shipping"`
	FirstConsumerOnly    bool   `json:"first_consumer_purchase"`
	CombinesWithOthers   bool   `json:"combines_with_other_discounts"`
	OnlyCheapestShipping bool   `json:"only_cheapest_shipping"`
}

// CreateCampaignCoupon crea el cupón compartido de una mitad y devuelve su
// id. Un código que Tiendanube no acepta (por ejemplo, porque ya existe)
// vuelve como recovery.ErrCouponCodeRejected.
func (c *Client) CreateCampaignCoupon(ctx context.Context, cp mailcampaign.Coupon) (int64, error) {
	const op = "tiendanube.CreateCampaignCoupon"
	req := campaignCouponRequest{Code: cp.Code, StartDate: cp.Start.Format(couponDateLayout), EndDate: cp.End.Format(couponDateLayout)}
	switch cp.Kind {
	case mailcampaign.OfferPercent:
		req.Type, req.Value = "percentage", strconv.Itoa(cp.Percent)+".00"
	case mailcampaign.OfferFreeShipping:
		req.Type, req.OnlyCheapestShipping = "shipping", true
	default:
		return 0, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("oferta sin cupón: %q", cp.Kind))
	}
	var out struct {
		ID int64 `json:"id"`
	}
	if err := c.post(ctx, op, "/coupons", req, &out); err != nil {
		if domain.KindOf(err) == domain.KindInvalidInput && strings.Contains(err.Error(), "code: ") {
			return 0, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("%w: %w", recovery.ErrCouponCodeRejected, err))
		}
		return 0, err
	}
	if out.ID <= 0 {
		return 0, domain.NewError(domain.KindUpstream, op, errMissingCouponID)
	}
	return out.ID, nil
}

// CouponUses es cuántas veces se usó el cupón (campo "used" de GET /coupons/{id}).
func (c *Client) CouponUses(ctx context.Context, id int64) (int, error) {
	const op = "tiendanube.CouponUses"
	var out struct {
		Used json.Number `json:"used"`
	}
	if err := c.get(ctx, op, "/coupons/"+strconv.FormatInt(id, 10), nil, &out); err != nil {
		return 0, err
	}
	if out.Used == "" {
		return 0, nil
	}
	n, err := out.Used.Int64()
	if err != nil {
		return 0, domain.NewError(domain.KindUpstream, op, fmt.Errorf("used no es un número: %w", err))
	}
	return int(n), nil
}
