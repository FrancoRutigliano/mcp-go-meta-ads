package tiendanube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// errMissingCouponID: Tiendanube respondió sin el id del cupón creado.
var errMissingCouponID = errors.New("Tiendanube creó el cupón pero no devolvió su id")

// couponDateLayout es el formato de fecha de los cupones de Tiendanube.
const couponDateLayout = "2006-01-02"

// couponRequest es el cupón del mail de recuperación (DECISIONES.md #55):
// porcentaje, un solo uso, con fecha de fin, sin sumarse a otros descuentos
// y sin cubrir el envío.
type couponRequest struct {
	Code                 string `json:"code"`
	Type                 string `json:"type"`
	Value                string `json:"value"`
	MaxUses              int    `json:"max_uses"`
	StartDate            string `json:"start_date"`
	EndDate              string `json:"end_date"`
	IncludesShipping     bool   `json:"includes_shipping"`
	FirstConsumerOnly    bool   `json:"first_consumer_purchase"`
	CombinesWithOthers   bool   `json:"combines_with_other_discounts"`
	OnlyCheapestShipping bool   `json:"only_cheapest_shipping"`
}

// CreateCoupon crea el cupón (POST /coupons) y devuelve su id. Necesita el
// permiso write_coupons. Un código que Tiendanube no acepta vuelve como
// domain.KindInvalidInput (422).
func (c *Client) CreateCoupon(ctx context.Context, cp recovery.Coupon) (int64, error) {
	const op = "tiendanube.CreateCoupon"
	req := couponRequest{
		Code: cp.Code, Type: "percentage", Value: strconv.Itoa(cp.Percent) + ".00", MaxUses: 1,
		StartDate: cp.StartDate.Format(couponDateLayout), EndDate: cp.EndDate.Format(couponDateLayout),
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

// DeleteCoupon borra el cupón (DELETE /coupons/{id}).
func (c *Client) DeleteCoupon(ctx context.Context, id int64) error {
	const op = "tiendanube.DeleteCoupon"
	var ignored json.RawMessage
	return c.send(ctx, op, http.MethodDelete, "/coupons/"+strconv.FormatInt(id, 10), nil, &ignored)
}
