package purchasemail

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

var now = time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)

func TestNewTemplate(t *testing.T) {
	tpl, err := NewTemplate("  ¡Gracias!  ", "Hola\r\n\r\nGracias  ", now)
	if err != nil {
		t.Fatal(err)
	}
	if tpl.Subject != "¡Gracias!" || tpl.Body != "Hola\n\nGracias" || tpl.Status != TemplatePending || !tpl.CreatedAt.Equal(now) {
		t.Fatalf("plantilla: %+v", tpl)
	}
	bad := map[string][2]string{
		"sin asunto":      {"", "x"},
		"asunto largo":    {strings.Repeat("a", maxSubjectRunes+1), "x"},
		"asunto 2 líneas": {"a\nb", "x"},
		"sin cuerpo":      {"a", "  "},
		"cuerpo largo":    {"a", strings.Repeat("a", maxBodyRunes+1)},
	}
	for name, in := range bad {
		if _, err := NewTemplate(in[0], in[1], now); !errors.Is(err, ErrInvalidTemplate) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestTemplateLifecycle(t *testing.T) {
	tpl, _ := NewTemplate("a", "b", now)
	if tpl.Expired(now.Add(ApprovalTTL-time.Second)) || !tpl.Expired(now.Add(ApprovalTTL)) {
		t.Fatal("vencimiento mal calculado")
	}
	on := tpl.Approved("franco", now)
	if on.Status != TemplateActive || on.ApprovedBy != "franco" || !on.ApprovedAt.Equal(now) || on.Expired(now.Add(72*time.Hour)) {
		t.Fatalf("activa: %+v", on)
	}
	if tpl.Status != TemplatePending {
		t.Fatal("Approved cambió la original")
	}
	off := on.Stopped("franco", now.Add(time.Hour))
	if off.Status != TemplateStopped || off.StoppedBy != "franco" || off.StoppedAt == nil {
		t.Fatalf("apagada: %+v", off)
	}
}

func TestEligible(t *testing.T) {
	on := now
	cases := map[string]struct {
		o    Order
		want bool
	}{
		"pagado después": {Order{ID: 1, PaidAt: on.Add(time.Minute)}, true},
		"pagado justo":   {Order{ID: 1, PaidAt: on}, true},
		"pagado antes":   {Order{ID: 1, PaidAt: on.Add(-time.Minute)}, false},
		"sin fecha":      {Order{ID: 1}, false},
		"sin id":         {Order{PaidAt: on}, false},
	}
	for name, c := range cases {
		if got := c.o.Eligible(on); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestNewMailAndSkip(t *testing.T) {
	tpl := Template{ID: 7}
	items := []recovery.Item{{Name: "Boina", Quantity: 1}}
	o := Order{ID: 99, Number: 1234, ContactEmail: " Maria@Mail.com ", ContactName: " María Gómez ", AcceptsMarketing: true,
		Total: domain.Money{Cents: 5000000}, Items: items}
	m := NewMail(o, tpl, now)
	if m.To != "maria@mail.com" || m.ContactName != "María Gómez" || m.TemplateID != 7 || m.OrderNumber != 1234 ||
		m.Total != 5000000 || m.Status != StatusSending {
		t.Fatalf("mail: %+v", m)
	}
	items[0].Name = "otro"
	if m.Items[0].Name != "Boina" {
		t.Fatal("los productos no se copiaron")
	}
	if r := m.SkipReason(o); r != "" {
		t.Fatalf("no tenía que omitirse: %s", r)
	}
	if r := NewMail(Order{ContactEmail: "no es mail", AcceptsMarketing: true}, tpl, now).SkipReason(o); r == "" {
		t.Fatal("sin mail válido tenía que omitirse")
	}
	noMkt := o
	noMkt.AcceptsMarketing = false
	if r := m.SkipReason(noMkt); r == "" {
		t.Fatal("sin permiso de novedades tenía que omitirse")
	}
	if s := m.WithStatus(StatusSkipped, "x"); s.Status != StatusSkipped || s.Detail != "x" || m.Status != StatusSending {
		t.Fatal("WithStatus")
	}
}

func TestCoupon(t *testing.T) {
	m := Mail{OrderID: 4821, ContactName: "María Gómez"}
	codes := m.CouponCodes()
	if len(codes) != 3 || codes[0] != "MARIA10" || codes[1] != "MARIAG10" || codes[2] != "MARIAG482110" {
		t.Fatalf("códigos: %v", codes)
	}
	ar := time.FixedZone("ART", -3*3600)
	c := NewCoupon("MARIA10", time.Date(2026, 12, 16, 22, 30, 0, 0, ar))
	if c.Percent != 10 || c.StartDate.Format("2006-01-02") != "2026-12-16" || c.EndDate.Format("2006-01-02") != "2027-01-15" {
		t.Fatalf("cupón: %+v", c)
	}
}

func TestCleanDetailHidesAddressesAndTruncates(t *testing.T) {
	got := CleanDetail("Resend (422): invalid `to` field: <Maria.G+x@mail.com.ar>, retry")
	if strings.Contains(got, "@") || !strings.Contains(got, "[mail]") {
		t.Fatalf("detalle = %q", got)
	}
	long := CleanDetail(strings.Repeat("a", maxDetailRunes+50))
	if n := len([]rune(long)); n != maxDetailRunes {
		t.Fatalf("largo = %d", n)
	}
	if m := (Mail{}).WithStatus(StatusFailed, "x@y.com"); m.Detail != "[mail]" {
		t.Fatalf("WithStatus no limpió: %q", m.Detail)
	}
}
