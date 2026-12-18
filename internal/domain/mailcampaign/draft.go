package mailcampaign

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mashats/meta-ads-manager/internal/domain/customer"
)

const (
	maxNameRunes       = 80
	maxSubjectRunes    = 150
	maxBodyRunes       = 3000
	maxButtonTextRunes = 40
	minPercent         = 5
	maxPercent         = 50
	// DefaultButtonText va si Duet no elige otro.
	DefaultButtonText = "Ver la tienda"
)

var couponCode = regexp.MustCompile(`^[A-Z0-9]{4,20}$`)

// Draft es lo que propone Duet.
type Draft struct {
	Name            string
	Variable        Variable
	Versions        []Version // sin Label: el servidor pone A y B
	Segment         Segment
	StartDate       time.Time // día de Argentina
	SkipDates       []time.Time
	DailyLimit      int
	ButtonText      string
	ButtonURL       string
	CouponValidDays int
}

// Rules son los límites que pone el servidor.
type Rules struct {
	DailyCap     int      // tope diario de mails de campaña
	AllowedHosts []string // el botón sólo lleva a la tienda
	Location     *time.Location
}

// New valida el borrador de Duet y arma la campaña pendiente.
func New(d Draft, r Rules, now time.Time) (Campaign, error) {
	c := Campaign{
		Name: strings.TrimSpace(d.Name), Variable: d.Variable, Segment: d.Segment,
		DailyLimit: d.DailyLimit, ButtonText: strings.TrimSpace(d.ButtonText), ButtonURL: strings.TrimSpace(d.ButtonURL),
		CouponValidDays: d.CouponValidDays, Status: StatusPending, CreatedAt: now,
	}
	if c.ButtonText == "" {
		c.ButtonText = DefaultButtonText
	}
	checks := []func() error{
		func() error { return checkName(c.Name) },
		func() error { return checkSegment(c.Segment) },
		func() error { return checkButton(c.ButtonText, c.ButtonURL, r.AllowedHosts) },
		func() error { return checkLimit(c.DailyLimit, len(d.Versions), r.DailyCap) },
	}
	for _, check := range checks {
		if err := check(); err != nil {
			return Campaign{}, err
		}
	}
	versions, err := cleanVersions(d.Versions)
	if err != nil {
		return Campaign{}, err
	}
	c.Versions = versions
	if err := checkVariable(c.Variable, versions); err != nil {
		return Campaign{}, err
	}
	if err := checkCoupon(c.HasOffer(), c.CouponValidDays); err != nil {
		return Campaign{}, err
	}
	if c.StartDate, c.SkipDates, err = cleanDates(d.StartDate, d.SkipDates, r.Location, now); err != nil {
		return Campaign{}, err
	}
	return c, nil
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

func checkName(name string) error {
	if name == "" || utf8.RuneCountInString(name) > maxNameRunes || strings.ContainsAny(name, "\r\n") {
		return invalid("el nombre va en una línea, de 1 a %d caracteres", maxNameRunes)
	}
	return nil
}

func checkSegment(s Segment) error {
	f := customer.Filter{MinOrders: s.MinOrders, MaxOrders: s.MaxOrders, BoughtWithinDays: s.BoughtWithinDays,
		NotBoughtInDays: s.NotBoughtInDays, OnlyMarketing: true}
	if err := f.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if s.MostRecent < 0 || s.MostRecent > MaxRecipients {
		return invalid("most_recent va de 0 a %d", MaxRecipients)
	}
	return nil
}

func checkButton(text, raw string, hosts []string) error {
	if utf8.RuneCountInString(text) > maxButtonTextRunes || strings.ContainsAny(text, "\r\n") {
		return invalid("el texto del botón va en una línea, hasta %d caracteres", maxButtonTextRunes)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || !slices.Contains(hosts, strings.ToLower(u.Hostname())) {
		return invalid("el botón tiene que llevar a la tienda con https (%s)", strings.Join(hosts, " o "))
	}
	return nil
}

func checkLimit(limit, versions, cap int) error {
	if versions < 1 || versions > MaxVersions {
		return invalid("van una o dos versiones")
	}
	if limit < versions || limit > cap {
		return invalid("daily_limit va de %d a %d mails por día (el tope del servidor)", versions, cap)
	}
	return nil
}

func checkCoupon(hasOffer bool, days int) error {
	switch {
	case hasOffer && (days < 1 || days > MaxCouponDays):
		return invalid("con oferta, coupon_valid_days va de 1 a %d", MaxCouponDays)
	case !hasOffer && days != 0:
		return invalid("coupon_valid_days va sólo si alguna versión tiene oferta")
	}
	return nil
}

func cleanVersions(in []Version) ([]Version, error) {
	out := make([]Version, 0, len(in))
	codes := map[string]bool{}
	for i, v := range in {
		v.Label = string(rune('A' + i))
		v.Subject = strings.TrimSpace(v.Subject)
		v.Body = strings.TrimSpace(strings.ReplaceAll(v.Body, "\r\n", "\n"))
		v.ProductIDs = append([]int64(nil), v.ProductIDs...)
		v.Offer.Code = strings.ToUpper(strings.TrimSpace(v.Offer.Code))
		v.ImageKey, v.ImageAlt = strings.TrimSpace(v.ImageKey), strings.TrimSpace(v.ImageAlt)
		v.Offer.CouponID = 0
		if err := checkVersion(v); err != nil {
			return nil, fmt.Errorf("versión %s: %w", v.Label, err)
		}
		if v.Offer.Code != "" {
			if codes[v.Offer.Code] {
				return nil, invalid("las dos versiones no pueden usar el mismo código de cupón")
			}
			codes[v.Offer.Code] = true
		}
		out = append(out, v)
	}
	return out, nil
}

func checkVersion(v Version) error {
	switch {
	case v.Subject == "" || utf8.RuneCountInString(v.Subject) > maxSubjectRunes || strings.ContainsAny(v.Subject, "\r\n"):
		return invalid("el asunto va en una línea, de 1 a %d caracteres", maxSubjectRunes)
	case v.Body == "" && !v.HasImage():
		return invalid("va texto, imagen principal (image_key) o las dos cosas")
	case utf8.RuneCountInString(v.Body) > maxBodyRunes:
		return invalid("el texto va hasta %d caracteres", maxBodyRunes)
	case badPlaceholder(v.Subject) || badPlaceholder(v.Body):
		return invalid("el único reemplazo permitido es %s", NamePlaceholder)
	case len(v.ProductIDs) > MaxProducts:
		return invalid("van hasta %d productos", MaxProducts)
	case v.SendHour < MinHour || v.SendHour > MaxHour:
		return invalid("send_hour va de %d a %d (hora de Argentina)", MinHour, MaxHour)
	}
	seen := map[int64]bool{}
	for _, id := range v.ProductIDs {
		if id <= 0 || seen[id] {
			return invalid("los product_ids van sin repetir y mayores que cero")
		}
		seen[id] = true
	}
	if err := checkImage(v); err != nil {
		return err
	}
	return checkOffer(v.Offer)
}

func badPlaceholder(s string) bool {
	rest := strings.ReplaceAll(s, NamePlaceholder, "")
	return strings.ContainsAny(rest, "{}")
}

func checkOffer(o Offer) error {
	switch o.Kind {
	case OfferNone:
		if o.Code != "" || o.Percent != 0 {
			return invalid("sin oferta no va código ni porcentaje")
		}
		return nil
	case OfferPercent:
		if o.Percent < minPercent || o.Percent > maxPercent {
			return invalid("el descuento va de %d a %d %%", minPercent, maxPercent)
		}
	case OfferFreeShipping:
		if o.Percent != 0 {
			return invalid("el envío gratis no lleva porcentaje")
		}
	default:
		return invalid("la oferta es descuento, envio_gratis o ninguna")
	}
	if !couponCode.MatchString(o.Code) {
		return invalid("el código del cupón va de 4 a 20 letras o números, sin espacios (ej. VERANO10A)")
	}
	return nil
}

// checkVariable exige que las versiones cambien sólo en la variable elegida
// (una sola variable por prueba, CLAUDE.md).
func checkVariable(v Variable, versions []Version) error {
	if len(versions) == 1 {
		if v != VarNone {
			return invalid("con una sola versión no hay variable que probar")
		}
		return nil
	}
	if !slices.Contains([]Variable{VarSubject, VarContent, VarOffer, VarHour}, v) {
		return invalid("la variable es asunto, contenido, oferta u horario")
	}
	diff := Differences(versions[0], versions[1])
	if len(diff) != 1 || diff[0] != v {
		return invalid("las versiones tienen que cambiar sólo en %s; cambian en %v", v, diff)
	}
	return nil
}

// Differences son las variables en las que a y b no son iguales. El código
// del cupón no cuenta: cada mitad tiene el suyo.
func Differences(a, b Version) []Variable {
	var out []Variable
	if a.Subject != b.Subject {
		out = append(out, VarSubject)
	}
	if a.Body != b.Body || !slices.Equal(a.ProductIDs, b.ProductIDs) || a.ImageKey != b.ImageKey || a.ImageAlt != b.ImageAlt {
		out = append(out, VarContent)
	}
	if a.Offer.Kind != b.Offer.Kind || a.Offer.Percent != b.Offer.Percent {
		out = append(out, VarOffer)
	}
	if a.SendHour != b.SendHour {
		out = append(out, VarHour)
	}
	return out
}

func cleanDates(start time.Time, skips []time.Time, loc *time.Location, now time.Time) (time.Time, []time.Time, error) {
	today := Day(now, loc)
	start = Day(start, loc)
	if start.Before(today) || start.After(today.AddDate(0, 0, MaxStartDays)) {
		return time.Time{}, nil, invalid("start_date va de hoy a %d días", MaxStartDays)
	}
	if len(skips) > MaxSkipDates {
		return time.Time{}, nil, invalid("van hasta %d días sin envío", MaxSkipDates)
	}
	out := make([]time.Time, 0, len(skips))
	for _, s := range skips {
		s = Day(s, loc)
		if s.Before(start) || slices.ContainsFunc(out, s.Equal) {
			return time.Time{}, nil, invalid("los días sin envío van desde start_date, sin repetir")
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b time.Time) int { return a.Compare(b) })
	return start, out, nil
}

// Day es el día de t en loc, a las 00:00.
func Day(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}
