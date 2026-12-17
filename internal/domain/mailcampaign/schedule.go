package mailcampaign

import (
	"slices"
	"time"
)

const (
	// maxScheduleDays acota la búsqueda de días de envío.
	maxScheduleDays = 400
	// CouponSlackDays es el margen del cupón por si el envío se atrasa
	// (un corte del servidor, o el tope diario compartido con otra campaña):
	// sin margen, un día de atraso frena la campaña.
	CouponSlackDays = 2
)

// PerVersionQuota es cuántos mails por día sale cada mitad: el límite
// diario repartido en partes iguales, así A y B salen juntas cada día.
func (c Campaign) PerVersionQuota() int {
	if len(c.Versions) == 0 {
		return 0
	}
	return c.DailyLimit / len(c.Versions)
}

// SendsOn dice si la campaña manda ese día (día a las 00:00).
func (c Campaign) SendsOn(day time.Time) bool {
	return !day.Before(c.StartDate) && !slices.ContainsFunc(c.SkipDates, day.Equal)
}

// VersionDue dice si la mitad v puede salir ahora: día de envío y ya es su hora.
func (c Campaign) VersionDue(v Version, now time.Time) bool {
	loc := c.StartDate.Location()
	return c.SendsOn(Day(now, loc)) && now.In(loc).Hour() >= v.SendHour
}

// SendDays son los primeros n días de envío desde el inicio.
func (c Campaign) SendDays(n int) []time.Time {
	out := make([]time.Time, 0, n)
	for d, i := c.StartDate, 0; len(out) < n && i < maxScheduleDays; d, i = d.AddDate(0, 0, 1), i+1 {
		if c.SendsOn(d) {
			out = append(out, d)
		}
	}
	return out
}

// DaysNeeded son los días de envío que hacen falta para la mitad más grande.
func (c Campaign) DaysNeeded(largestVersion int) int {
	q := c.PerVersionQuota()
	if q <= 0 || largestVersion <= 0 {
		return 0
	}
	return (largestVersion + q - 1) / q
}

// LastSendDay es el último día de envío previsto, o el inicio si no hay grupo.
func (c Campaign) LastSendDay(largestVersion int) time.Time {
	days := c.SendDays(max(c.DaysNeeded(largestVersion), 1))
	if len(days) == 0 {
		return c.StartDate
	}
	return days[len(days)-1]
}

// PlanCouponEnd es el último día del cupón: el último envío previsto más
// los días que dura y el margen por atrasos. Un solo código por mitad, así
// que vale para todos.
func (c Campaign) PlanCouponEnd(largestVersion int) time.Time {
	return c.LastSendDay(largestVersion).AddDate(0, 0, c.CouponValidDays+CouponSlackDays)
}

// StartsInPast dice si la fecha de inicio ya pasó: aprobarla correría el
// calendario y el cupón quedaría corto.
func (c Campaign) StartsInPast(now time.Time) bool {
	return c.StartDate.Before(Day(now, c.StartDate.Location()))
}

// CouponLastsFor dice si a quien recibe el mail hoy el cupón le dura los
// días prometidos. Si el envío se atrasó, no tiene que salir con un cupón
// que vence antes.
func (c Campaign) CouponLastsFor(now time.Time) bool {
	if c.CouponEnd == nil || !c.HasOffer() {
		return true
	}
	today := Day(now, c.StartDate.Location())
	return !today.AddDate(0, 0, c.CouponValidDays).After(*c.CouponEnd)
}

// InLocation pasa las fechas de la campaña (que la base guarda sin hora) al
// mismo día en loc, la zona de la cuenta.
func (c Campaign) InLocation(loc *time.Location) Campaign {
	at := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc) }
	c.StartDate = at(c.StartDate)
	skips := make([]time.Time, len(c.SkipDates))
	for i, s := range c.SkipDates {
		skips[i] = at(s)
	}
	c.SkipDates = skips
	if c.CouponEnd != nil {
		end := at(*c.CouponEnd)
		c.CouponEnd = &end
	}
	return c
}
