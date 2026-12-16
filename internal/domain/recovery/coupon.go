package recovery

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// Cupón del mail de recuperación (DECISIONES.md #55): único, de un solo uso,
// con el nombre de la persona. Se crea en Tiendanube recién cuando Franco
// aprueba el mail, se aplica al carrito y va en el mail.
const (
	// CouponPercent es el único descuento permitido.
	CouponPercent = 10
	// CouponValidDays es cuánto dura el cupón desde que sale el mail.
	CouponValidDays = 7
	// maxCodeNameRunes corta nombres largos para que el código se lea fácil.
	maxCodeNameRunes = 12
	// fallbackCodeName va cuando el carrito no tiene un nombre usable.
	fallbackCodeName = "CLIENTE"
	// cartDigits son los dígitos del carrito del último código posible.
	cartDigits = 10000
)

// ErrCouponCodeRejected: Tiendanube no aceptó el código (por ejemplo, ya
// existe). Es el único error que hace probar el código siguiente.
var ErrCouponCodeRejected = errors.New("Tiendanube no aceptó el código del cupón")

// CouponMinTotal: el cupón va sólo en carritos de más de 100.000 pesos.
var CouponMinTotal = domain.Money{Cents: 100_000 * 100}

// Coupon es el cupón a crear en Tiendanube.
type Coupon struct {
	Code      string
	Percent   int
	StartDate time.Time // día en que sale el mail, en la zona de la cuenta
	EndDate   time.Time // último día en que vale
}

// NewCoupon arma el cupón que vale CouponValidDays días desde from.
func NewCoupon(code string, percent int, from time.Time) Coupon {
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, from.Location())
	return Coupon{Code: code, Percent: percent, StartDate: start, EndDate: start.AddDate(0, 0, CouponValidDays)}
}

// CouponCodes son los códigos a probar, en orden: el primer nombre
// (MARIA10), con la inicial del apellido (MARIAG10) y con los últimos
// cuatro dígitos del carrito (MARIAG482110). Sólo letras y números, como
// pide Tiendanube.
func CouponCodes(contactName string, checkoutID int64, percent int) []string {
	words := strings.Fields(contactName)
	first, initial := fallbackCodeName, ""
	if len(words) > 0 {
		if w := codeWord(words[0]); w != "" {
			first = truncateRunes(w, maxCodeNameRunes)
		}
	}
	if len(words) > 1 && first != fallbackCodeName {
		if w := codeWord(words[len(words)-1]); w != "" {
			initial = w[:1]
		}
	}
	pct := strconv.Itoa(percent)
	digits := fmt.Sprintf("%04d", checkoutID%cartDigits)
	codes := []string{first + pct}
	if initial != "" {
		codes = append(codes, first+initial+pct)
	}
	return append(codes, first+initial+digits+pct)
}

// codeWord pasa una palabra a mayúsculas sin acentos y deja sólo A-Z y 0-9.
func codeWord(w string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(w) {
		if unicode.Is(unicode.Mn, r) {
			continue // la marca del acento o de la eñe
		}
		r = unicode.ToUpper(r)
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// validateCoupon: sin cupón, o CouponPercent en un carrito de más de
// CouponMinTotal.
func validateCoupon(percent int, c Checkout) error {
	switch {
	case percent == 0:
		return nil
	case percent != CouponPercent:
		return fmt.Errorf("%w: el cupón sólo puede ser de %d %% (o 0 para mandarlo sin cupón)", ErrInvalidDraft, CouponPercent)
	case c.Total.Cents <= CouponMinTotal.Cents:
		return fmt.Errorf("%w: el cupón va sólo en carritos de más de %s (este es de %s)",
			ErrInvalidDraft, CouponMinTotal.PesosText(), c.Total.PesosText())
	}
	return nil
}

// CheckCoupon revisa el cupón del mail contra el carrito como está ahora: el
// carrito puede haber bajado del mínimo entre la propuesta y la aprobación.
func (e Email) CheckCoupon(c Checkout) error { return validateCoupon(e.CouponPercent, c) }

// CouponCodePreview es el código del cupón: el creado, o el que se va a
// intentar primero si todavía no se creó. "" si el mail no lleva cupón.
func (e Email) CouponCodePreview() string {
	switch {
	case e.CouponCode != "":
		return e.CouponCode
	case e.CouponPercent > 0:
		return CouponCodes(e.ContactName, e.CheckoutID, e.CouponPercent)[0]
	}
	return ""
}
