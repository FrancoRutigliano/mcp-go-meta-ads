package mailcampaign

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var art = time.FixedZone("ART", -3*60*60)

func ptr(n int) *int { return &n }

var now = time.Date(2026, 12, 17, 15, 0, 0, 0, art)

func rules() Rules {
	return Rules{DailyCap: 90, AllowedHosts: []string{"www.mashats.com.ar", "mashats.com.ar"}, Location: art}
}

func draft() Draft {
	return Draft{
		Name: "Semana 1: asunto", Variable: VarSubject,
		Versions: []Version{
			{Subject: "Llegó el Piluso Fiji", Body: "Hola", ProductIDs: []int64{1, 2}, SendHour: 10},
			{Subject: "{nombre}, tu sombrero", Body: "Hola", ProductIDs: []int64{1, 2}, SendHour: 10},
		},
		Segment:   Segment{BoughtWithinDays: ptr(365)},
		StartDate: time.Date(2026, 12, 21, 0, 0, 0, 0, art), DailyLimit: 70,
		ButtonURL: "https://www.mashats.com.ar/verano",
	}
}

func TestNewAcceptsAValidABTest(t *testing.T) {
	c, err := New(draft(), rules(), now)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.Status != StatusPending || c.Versions[0].Label != "A" || c.Versions[1].Label != "B" {
		t.Fatalf("campaña mal armada: %+v", c)
	}
	if c.ButtonText != DefaultButtonText || c.PerVersionQuota() != 35 {
		t.Fatalf("botón %q, cupo %d", c.ButtonText, c.PerVersionQuota())
	}
}

func TestNewRejects(t *testing.T) {
	cases := map[string]func(d *Draft){
		"sin nombre":            func(d *Draft) { d.Name = " " },
		"dos variables":         func(d *Draft) { d.Versions[1].SendHour = 20 },
		"variable equivocada":   func(d *Draft) { d.Variable = VarHour },
		"sin variable con dos":  func(d *Draft) { d.Variable = VarNone },
		"versiones iguales":     func(d *Draft) { d.Versions[1].Subject = d.Versions[0].Subject },
		"una con variable":      func(d *Draft) { d.Versions = d.Versions[:1] },
		"tres versiones":        func(d *Draft) { d.Versions = append(d.Versions, d.Versions[0]) },
		"botón a otro sitio":    func(d *Draft) { d.ButtonURL = "https://evil.example/verano" },
		"botón sin https":       func(d *Draft) { d.ButtonURL = "http://www.mashats.com.ar/" },
		"pasa el tope":          func(d *Draft) { d.DailyLimit = 91 },
		"empieza ayer":          func(d *Draft) { d.StartDate = now.AddDate(0, 0, -1) },
		"empieza muy tarde":     func(d *Draft) { d.StartDate = now.AddDate(0, 0, MaxStartDays+1) },
		"hora de madrugada":     func(d *Draft) { d.Versions[0].SendHour, d.Versions[1].SendHour = 3, 3 },
		"otro reemplazo":        func(d *Draft) { d.Versions[0].Body = "Hola {apellido}" },
		"cinco productos":       func(d *Draft) { d.Versions[0].ProductIDs = []int64{1, 2, 3, 4, 5} },
		"producto repetido":     func(d *Draft) { d.Versions[0].ProductIDs = []int64{1, 1} },
		"filtro sin sentido":    func(d *Draft) { d.Segment.MinOrders, d.Segment.MaxOrders = ptr(3), ptr(1) },
		"most_recent negativo":  func(d *Draft) { d.Segment.MostRecent = -1 },
		"skip antes de empezar": func(d *Draft) { d.SkipDates = []time.Time{now} },
		"días de cupón sin oferta": func(d *Draft) {
			d.CouponValidDays = 3
		},
		"asunto de dos líneas": func(d *Draft) { d.Versions[0].Subject = "a\nb" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			d := draft()
			d.Versions = append([]Version(nil), d.Versions...)
			mutate(&d)
			if _, err := New(d, rules(), now); !errors.Is(err, ErrInvalid) {
				t.Fatalf("esperaba ErrInvalid, vino %v", err)
			}
		})
	}
}

func offerDraft() Draft {
	d := draft()
	d.Variable = VarOffer
	d.Versions = []Version{
		{Subject: "Verano", Body: "Hola", SendHour: 10},
		{Subject: "Verano", Body: "Hola", SendHour: 10, Offer: Offer{Kind: OfferFreeShipping, Code: "envio72b"}},
	}
	d.CouponValidDays = 3
	return d
}

func TestNewOffers(t *testing.T) {
	c, err := New(offerDraft(), rules(), now)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.Versions[1].Offer.Code != "ENVIO72B" || !c.HasOffer() {
		t.Fatalf("oferta mal armada: %+v", c.Versions[1].Offer)
	}
	bad := map[string]func(d *Draft){
		"sin días de cupón":        func(d *Draft) { d.CouponValidDays = 0 },
		"código corto":             func(d *Draft) { d.Versions[1].Offer.Code = "AB" },
		"envío con porcentaje":     func(d *Draft) { d.Versions[1].Offer.Percent = 10 },
		"descuento fuera de rango": func(d *Draft) { d.Versions[1].Offer = Offer{Kind: OfferPercent, Percent: 80, Code: "VERANO80"} },
		"oferta desconocida":       func(d *Draft) { d.Versions[1].Offer.Kind = "regalo" },
		"código sin oferta":        func(d *Draft) { d.Versions[0].Offer.Code = "VERANO10" },
		"mismo código en las dos": func(d *Draft) {
			d.Variable = VarOffer
			d.Versions[0].Offer = Offer{Kind: OfferPercent, Percent: 10, Code: "ENVIO72B"}
		},
	}
	for name, mutate := range bad {
		t.Run(name, func(t *testing.T) {
			d := offerDraft()
			d.Versions = append([]Version(nil), d.Versions...)
			mutate(&d)
			if _, err := New(d, rules(), now); !errors.Is(err, ErrInvalid) {
				t.Fatalf("esperaba ErrInvalid, vino %v", err)
			}
		})
	}
}

func TestDifferencesIgnoresCouponCode(t *testing.T) {
	a := Version{Subject: "x", Offer: Offer{Kind: OfferPercent, Percent: 10, Code: "AAAA"}}
	b := a
	b.Offer.Code = "BBBB"
	if got := Differences(a, b); len(got) != 0 {
		t.Fatalf("diferencias %v", got)
	}
	b.ProductIDs = []int64{1}
	if got := Differences(a, b); len(got) != 1 || got[0] != VarContent {
		t.Fatalf("diferencias %v", got)
	}
}

func TestSchedule(t *testing.T) {
	d := offerDraft()
	d.SkipDates = []time.Time{time.Date(2026, 12, 22, 0, 0, 0, 0, art)}
	c, err := New(d, rules(), now)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	days := c.SendDays(3)
	want := []int{21, 23, 24}
	for i, d := range days {
		if d.Day() != want[i] {
			t.Fatalf("días %v", days)
		}
	}
	// 105 por mitad con cupo de 35: 3 días, el último el 24; el cupón dura 3 más y 2 de margen.
	if c.DaysNeeded(105) != 3 || c.LastSendDay(105).Day() != 24 || c.PlanCouponEnd(105).Day() != 29 {
		t.Fatalf("días %d, último %v, cupón %v", c.DaysNeeded(105), c.LastSendDay(105), c.PlanCouponEnd(105))
	}
	if c.StartsInPast(time.Date(2026, 12, 21, 23, 0, 0, 0, art)) || !c.StartsInPast(time.Date(2026, 12, 22, 0, 30, 0, 0, art)) {
		t.Fatal("la fecha de inicio pasa al día siguiente, no antes")
	}
	if c.LastSendDay(0) != c.StartDate {
		t.Fatal("sin grupo, el último día es el inicio")
	}
	v := c.Versions[0]
	if c.VersionDue(v, time.Date(2026, 12, 21, 9, 59, 0, 0, art)) || !c.VersionDue(v, time.Date(2026, 12, 21, 10, 0, 0, 0, art)) {
		t.Fatal("la hora de envío no se respeta")
	}
	if c.VersionDue(v, time.Date(2026, 12, 22, 12, 0, 0, 0, art)) {
		t.Fatal("salió un día marcado sin envío")
	}
	end := c.PlanCouponEnd(105)
	c.CouponEnd = &end
	if !c.CouponLastsFor(time.Date(2026, 12, 26, 12, 0, 0, 0, art)) || c.CouponLastsFor(time.Date(2026, 12, 27, 12, 0, 0, 0, art)) {
		t.Fatal("el cupón tiene que durar los días prometidos a cada persona")
	}
}

func TestSplitAlternatesVersions(t *testing.T) {
	rs := make([]Recipient, 5)
	for i := range rs {
		rs[i].CustomerID = int64(i + 1)
	}
	got := Split(rs, []string{"A", "B"}, []int{4, 3, 2, 1, 0})
	count := map[string]int{}
	for _, r := range got {
		count[r.Version]++
		if r.Status != RecipientPending {
			t.Fatalf("estado %s", r.Status)
		}
	}
	if count["A"] != 3 || count["B"] != 2 || got[0].CustomerID != 5 {
		t.Fatalf("reparto %v, primero %d", count, got[0].CustomerID)
	}
}

func TestPersonalize(t *testing.T) {
	cases := map[string][2]string{
		"con nombre":        {"{nombre}, tu sombrero", "María"},
		"sin nombre":        {"{nombre}, tu sombrero", ""},
		"al final":          {"Hola, {nombre}", ""},
		"en medio":          {"Para vos {nombre} este verano", ""},
		"sin reemplazo":     {"Llegó el verano", ""},
		"solo el reemplazo": {"{nombre}", ""},
	}
	want := map[string]string{
		"con nombre": "María, tu sombrero", "sin nombre": "Tu sombrero", "al final": "Hola",
		"en medio": "Para vos este verano", "sin reemplazo": "Llegó el verano", "solo el reemplazo": "",
	}
	for name, c := range cases {
		if got := Personalize(c[0], c[1]); got != want[name] {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestBrakeReason(t *testing.T) {
	cases := []struct {
		h    Health
		stop bool
	}{
		{Health{Sent: 10, Bounced: 3}, false},
		{Health{Sent: 100, Bounced: 3}, false},
		{Health{Sent: 100, Bounced: 4}, true},
		{Health{Sent: 500, Complained: 1}, true},
		{Health{Sent: 2000, Complained: 2}, false},
	}
	for _, c := range cases {
		if got := c.h.BrakeReason() != ""; got != c.stop {
			t.Errorf("%+v: frena %v", c.h, got)
		}
	}
}

func TestStatusHelpers(t *testing.T) {
	c, _ := New(offerDraft(), rules(), now)
	if c.Expired(now.Add(time.Hour)) || !c.Expired(now.Add(ApprovalTTL)) {
		t.Fatal("vencimiento mal")
	}
	end := now.AddDate(0, 0, 5)
	on := c.Approved("franco", now, c.Versions, &end, 10)
	if on.Status != StatusSending || on.Recipients != 10 || on.ApprovedBy != "franco" {
		t.Fatalf("aprobada mal: %+v", on)
	}
	if _, ok := on.Version("B"); !ok {
		t.Fatal("falta la versión B")
	}
	if _, ok := on.Version("C"); ok {
		t.Fatal("no hay versión C")
	}
	off := on.Stopped("freno", "rebote", now)
	if off.Status != StatusStopped || off.Detail != "rebote" {
		t.Fatalf("frenada mal: %+v", off)
	}
	r := Recipient{}.WithStatus(RecipientFailed, "falló para maria@example.com")
	if strings.Contains(r.Detail, "@") {
		t.Fatalf("el detalle muestra un mail: %q", r.Detail)
	}
}

func TestSegmentDescribe(t *testing.T) {
	one, two, year, old := 1, 2, 365, 180
	cases := map[string]struct {
		s    Segment
		want string
	}{
		"todos":         {Segment{}, "clientes que aceptaron recibir novedades"},
		"exactas":       {Segment{MinOrders: &one, MaxOrders: &one}, "con 1 compras"},
		"rango":         {Segment{MinOrders: &one, MaxOrders: &two, BoughtWithinDays: &year}, "con 1 a 2 compras, que compraron en los últimos 365 días"},
		"mínimo":        {Segment{MinOrders: &two}, "con 2 compras o más"},
		"máximo":        {Segment{MaxOrders: &one, NotBoughtInDays: &old}, "con 1 compras o menos, que no compran hace más de 180 días"},
		"más recientes": {Segment{MostRecent: 540}, "sólo los 540 que compraron más recientemente"},
	}
	for name, tc := range cases {
		if got := tc.s.Describe(); !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q no tiene %q", name, got, tc.want)
		}
	}
}
