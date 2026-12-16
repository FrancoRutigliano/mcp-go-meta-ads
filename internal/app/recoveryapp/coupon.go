package recoveryapp

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// errNoCouponGateway: el servicio se armó sin Tiendanube para cupones.
var errNoCouponGateway = errors.New("el servidor no tiene cómo crear cupones")

// issueCoupon crea el cupón único en Tiendanube y lo aplica al carrito
// (DECISIONES.md #55). Prueba los códigos en orden y pasa al siguiente sólo
// si Tiendanube rechaza el código; cualquier otro error corta. Si no se pudo
// aplicar al carrito, borra el cupón para que no quede suelto.
func (s *Service) issueCoupon(ctx context.Context, e recovery.Email) (recovery.Email, error) {
	if s.coupons == nil {
		return e, errNoCouponGateway
	}
	from := s.couponFrom(e)
	var rejected error
	for _, code := range recovery.CouponCodes(e.ContactName, e.CheckoutID, e.CouponPercent) {
		id, err := s.coupons.CreateCoupon(ctx, recovery.NewCoupon(code, e.CouponPercent, from))
		if errors.Is(err, recovery.ErrCouponCodeRejected) {
			rejected = err
			continue
		}
		if domain.KindOf(err) == domain.KindUpstream {
			// Sin respuesta clara: Tiendanube pudo haberlo creado igual.
			return e, fmt.Errorf("Tiendanube no confirmó el cupón %s: %w. Fijate en Tiendanube si quedó el cupón %s y borralo", code, err, code)
		}
		if err != nil {
			return e, fmt.Errorf("Tiendanube no creó el cupón %s: %w", code, err)
		}
		withCoupon := e
		withCoupon.CouponID, withCoupon.CouponCode = id, code
		if err := s.checkouts.AssignCoupon(ctx, e.CheckoutID, id); err != nil {
			return e, fmt.Errorf("Tiendanube no aplicó el cupón %s al carrito: %w%s", code, err, s.dropCoupon(ctx, withCoupon))
		}
		return withCoupon, nil
	}
	return e, fmt.Errorf("Tiendanube no aceptó ningún código de cupón: %w", rejected)
}

// dropCoupon borra el cupón del mail que no salió (si ya no existe, listo). Devuelve el texto a sumar
// al detalle si no se pudo borrar, para que Franco lo borre a mano.
func (s *Service) dropCoupon(ctx context.Context, e recovery.Email) string {
	if e.CouponID == 0 || s.coupons == nil {
		return ""
	}
	if err := s.coupons.DeleteCoupon(ctx, e.CouponID); err != nil && domain.KindOf(err) != domain.KindNotFound {
		return fmt.Sprintf(" (y no se pudo borrar el cupón %s: borralo a mano en Tiendanube: %v)", e.CouponCode, err)
	}
	return ""
}

// couponFrom es desde cuándo vale el cupón: el intento de envío o, en la
// vista previa, ahora. En la zona de la cuenta.
func (s *Service) couponFrom(e recovery.Email) time.Time {
	from := s.now()
	if e.AttemptedAt != nil {
		from = *e.AttemptedAt
	}
	return from.In(s.loc)
}

// couponView es el cupón como lo ve quien recibe el mail.
type couponView struct {
	Code, Percent, Until string
}

// couponFor arma el cupón del mail; nil si no lleva.
func (s *Service) couponFor(e recovery.Email) *couponView {
	code := e.CouponCodePreview()
	if code == "" {
		return nil
	}
	c := recovery.NewCoupon(code, e.CouponPercent, s.couponFrom(e))
	return &couponView{Code: c.Code, Percent: strconv.Itoa(c.Percent) + " %", Until: c.EndDate.Format("02/01")}
}
