package approvalweb

import (
	"context"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/campaignapp"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
)

type fakeCampaigns struct {
	c        mailcampaign.Campaign
	audience int
	test     campaignapp.TestState
	approved []int64
	stopped  []int64
	unsubbed []int64
	images   map[string]string // imágenes del bucket por clave
	imageErr error
}

func (f *fakeCampaigns) Get(_ context.Context, id int64) (mailcampaign.Campaign, error) {
	if id != f.c.ID {
		return mailcampaign.Campaign{}, domain.NewError(domain.KindNotFound, "fake", fmt.Errorf("no existe %d", id))
	}
	return f.c, nil
}

func (f *fakeCampaigns) Approve(_ context.Context, id int64, proof, seen string) (mailcampaign.Campaign, error) {
	if err := mailcampaign.CheckTest(f.test.Last, f.test.Found, f.test.Current, seen); err != nil {
		return mailcampaign.Campaign{}, domain.NewError(domain.KindInvalidInput, "fake", err)
	}
	if proof != goodCode {
		return mailcampaign.Campaign{}, fmt.Errorf("%w: código incorrecto o vencido", registryapp.ErrApprovalUnverified)
	}
	f.approved = append(f.approved, id)
	return f.c.Approved("franco", testNow, f.c.Versions, nil, f.audience), nil
}

func (f *fakeCampaigns) Stop(_ context.Context, id int64, proof string) (mailcampaign.Campaign, error) {
	if proof != goodCode {
		return mailcampaign.Campaign{}, fmt.Errorf("%w: código incorrecto o vencido", registryapp.ErrApprovalUnverified)
	}
	f.stopped = append(f.stopped, id)
	return f.c.Stopped("franco", "la frenó Franco", testNow), nil
}

func (f *fakeCampaigns) Unsubscribe(_ context.Context, id int64) error {
	f.unsubbed = append(f.unsubbed, id)
	return nil
}

func (f *fakeCampaigns) TestState(context.Context, mailcampaign.Campaign) (campaignapp.TestState, error) {
	return f.test, nil
}

func (f *fakeCampaigns) AudienceSize(context.Context, mailcampaign.Campaign) (int, error) {
	if f.audience == 0 {
		return 0, domain.NewError(domain.KindInvalidInput, "fake", mailcampaign.ErrNoRecipients)
	}
	return f.audience, nil
}

func (f *fakeCampaigns) Preview(_ context.Context, c mailcampaign.Campaign) ([]campaignapp.VersionPreview, error) {
	out := make([]campaignapp.VersionPreview, len(c.Versions))
	for i, v := range c.Versions {
		out[i] = campaignapp.VersionPreview{Label: v.Label, Subject: v.Subject,
			Body: template.HTML(`<div>` + template.HTMLEscapeString(v.Body) + `</div>`)} //nolint:gosec
	}
	return out, nil
}

func newCampaignHandler(t *testing.T, f *fakeCampaigns) (http.Handler, Links) {
	t.Helper()
	signer := newTestSigner(t, testNow)
	h := NewHandler(signer, &fakeRegistry{}, "https://mcp.example", slog.New(slog.NewTextHandler(io.Discard, nil)), WithCampaigns(f))
	return h, NewLinks("https://mcp.example", signer)
}

func pendingCampaign() mailcampaign.Campaign {
	year := 365
	return mailcampaign.Campaign{ID: 9, Name: "Semana 1", Variable: mailcampaign.VarOffer,
		Segment: mailcampaign.Segment{BoughtWithinDays: &year},
		Versions: []mailcampaign.Version{
			{Label: "A", Subject: "Verano <3", Body: "Hola <b>", SendHour: 10},
			{Label: "B", Subject: "Verano <3", Body: "Hola <b>", SendHour: 10,
				Offer: mailcampaign.Offer{Kind: mailcampaign.OfferFreeShipping, Code: "ENVIOB"}},
		},
		StartDate: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), SkipDates: []time.Time{time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)},
		DailyLimit: 70, CouponValidDays: 3, Status: mailcampaign.StatusPending, CreatedAt: testNow}
}

// testedCampaign tiene una prueba del contenido de hoy.
func testedCampaign() campaignapp.TestState {
	return campaignapp.TestState{Current: "huella-hoy", Found: true,
		Last: mailcampaign.TestMail{Fingerprint: "huella-hoy", Status: mailcampaign.TestSent, CreatedAt: testNow}}
}

func TestCampaignApprovePage(t *testing.T) {
	f := &fakeCampaigns{c: pendingCampaign(), audience: 209, test: testedCampaign()}
	h, links := newCampaignHandler(t, f)
	link, _ := links.CampaignApprove(9)

	body := get(h, strings.TrimPrefix(link, "https://mcp.example")).Body.String()
	for _, want := range []string{"Semana 1", "la oferta", "últimos 365 días", "35 por versión", "21/12/2026", "no sale el 25/12",
		"envío gratis (el más barato) con el código ENVIOB", "209 (el número final", "Versión A", "Versión B", "Verano &lt;3", "Hola &lt;b&gt;",
		"Aprobar y programar"} {
		if !strings.Contains(body, want) {
			t.Errorf("falta %q en la página", want)
		}
	}
	if bad := post(h, PathCampaignApprove, url.Values{"t": {tokenOf(t, link)}, "code": {"000000"}}, nil); bad.Code == http.StatusOK || len(f.approved) != 0 {
		t.Fatalf("código malo: %d %v", bad.Code, f.approved)
	}
	ok := post(h, PathCampaignApprove, url.Values{"t": {tokenOf(t, link)}, "code": {goodCode}, "prueba": {"huella-hoy"}}, nil)
	if ok.Code != http.StatusOK || len(f.approved) != 1 || !strings.Contains(ok.Body.String(), "Quedaron 209 personas") {
		t.Fatalf("aprobar: %d %v %s", ok.Code, f.approved, ok.Body.String())
	}
}

func TestCampaignApprovePage_EmptyGroupIsShown(t *testing.T) {
	f := &fakeCampaigns{c: pendingCampaign()}
	h, links := newCampaignHandler(t, f)
	link, _ := links.CampaignApprove(9)
	if rr := get(h, strings.TrimPrefix(link, "https://mcp.example")); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "nadie") {
		t.Fatalf("grupo vacío: %d %s", rr.Code, rr.Body.String())
	}
}

func TestCampaignStopPage(t *testing.T) {
	c := pendingCampaign().Approved("franco", testNow, pendingCampaign().Versions, nil, 209)
	f := &fakeCampaigns{c: c}
	h, links := newCampaignHandler(t, f)

	approve, _ := links.CampaignApprove(9)
	if rr := post(h, PathCampaignStop, url.Values{"t": {tokenOf(t, approve)}, "code": {goodCode}}, nil); rr.Code != http.StatusNotFound {
		t.Fatalf("link cruzado: %d", rr.Code)
	}
	if rr := post(h, PathCampaignApprove, url.Values{"t": {tokenOf(t, approve)}, "code": {goodCode}}, nil); len(f.approved) != 0 ||
		strings.Contains(rr.Body.String(), "<form") {
		t.Fatal("aprobó una campaña que ya sale")
	}
	stop, _ := links.CampaignStop(9)
	rr := post(h, PathCampaignStop, url.Values{"t": {tokenOf(t, stop)}, "code": {goodCode}}, nil)
	if rr.Code != http.StatusOK || len(f.stopped) != 1 || !strings.Contains(rr.Body.String(), "Frenada") {
		t.Fatalf("frenar: %d %v", rr.Code, f.stopped)
	}
	missing, _ := links.CampaignStop(99)
	if rr := get(h, strings.TrimPrefix(missing, "https://mcp.example")); rr.Code != http.StatusNotFound {
		t.Fatalf("inexistente: %d", rr.Code)
	}
}

func TestCampaignUnsubscribe(t *testing.T) {
	f := &fakeCampaigns{c: pendingCampaign()}
	h, links := newCampaignHandler(t, f)
	link := links.CampaignUnsubscribe(31)
	if rr := get(h, strings.TrimPrefix(link, "https://mcp.example")); rr.Code != http.StatusOK || len(f.unsubbed) != 0 {
		t.Fatalf("GET: %d", rr.Code)
	}
	if rr := post(h, PathCampaignUnsubscribe, url.Values{"t": {tokenOf(t, link)}}, nil); rr.Code != http.StatusOK || f.unsubbed[0] != 31 {
		t.Fatalf("POST: %d %v", rr.Code, f.unsubbed)
	}
	if rr := post(h, PathCampaignUnsubscribe, url.Values{"t": {tokenOf(t, links.PurchaseUnsubscribe(31))}}, nil); rr.Code != http.StatusNotFound {
		t.Fatalf("link de otra baja: %d", rr.Code)
	}
}

func TestCampaignApprovePage_NeedsTheTestMail(t *testing.T) {
	link := func(t *testing.T, f *fakeCampaigns) (http.Handler, string) {
		h, links := newCampaignHandler(t, f)
		l, _ := links.CampaignApprove(9)
		return h, l
	}
	t.Run("sin prueba no hay dónde poner el código", func(t *testing.T) {
		f := &fakeCampaigns{c: pendingCampaign(), audience: 209}
		h, l := link(t, f)
		body := get(h, strings.TrimPrefix(l, "https://mcp.example")).Body.String()
		if strings.Contains(body, `name="code"`) || !strings.Contains(body, "send_test_mail") {
			t.Fatalf("sin prueba la página no pide el código: %s", body)
		}
		rr := post(h, PathCampaignApprove, url.Values{"t": {tokenOf(t, l)}, "code": {goodCode}}, nil)
		if len(f.approved) != 0 || !strings.Contains(rr.Body.String(), "falta la prueba") {
			t.Fatalf("aprobó sin prueba: %v %s", f.approved, rr.Body.String())
		}
	})
	t.Run("con prueba pide el check y el código", func(t *testing.T) {
		f := &fakeCampaigns{c: pendingCampaign(), audience: 209, test: testedCampaign()}
		h, l := link(t, f)
		body := get(h, strings.TrimPrefix(l, "https://mcp.example")).Body.String()
		for _, want := range []string{`type="checkbox"`, `name="prueba"`, `value="huella-hoy"`, "required", `name="code"`, "12/12 19:00"} {
			if !strings.Contains(body, want) {
				t.Errorf("falta %q en la página", want)
			}
		}
		rr := post(h, PathCampaignApprove, url.Values{"t": {tokenOf(t, l)}, "code": {goodCode}}, nil)
		if len(f.approved) != 0 || !strings.Contains(rr.Body.String(), "marcá que recibiste la prueba") {
			t.Fatalf("aprobó sin el check: %v %s", f.approved, rr.Body.String())
		}
	})
	t.Run("si la campaña cambió, el check se borra", func(t *testing.T) {
		st := testedCampaign()
		st.Current = "huella-nueva"
		f := &fakeCampaigns{c: pendingCampaign(), audience: 209, test: st}
		h, l := link(t, f)
		body := get(h, strings.TrimPrefix(l, "https://mcp.example")).Body.String()
		if strings.Contains(body, `name="prueba"`) || strings.Contains(body, `name="code"`) || !strings.Contains(body, "cambió") {
			t.Fatalf("con la prueba vieja no hay check: %s", body)
		}
		rr := post(h, PathCampaignApprove, url.Values{"t": {tokenOf(t, l)}, "code": {goodCode}, "prueba": {"huella-hoy"}}, nil)
		if len(f.approved) != 0 || strings.Contains(rr.Body.String(), `name="prueba"`) || strings.Contains(rr.Body.String(), "Programada") {
			t.Fatalf("aprobó o volvió a mostrar el check viejo: %v %s", f.approved, rr.Body.String())
		}
	})
}

func TestCampaignTestUnsubscribeDoesNotUnsubscribe(t *testing.T) {
	f := &fakeCampaigns{c: pendingCampaign()}
	h, links := newCampaignHandler(t, f)
	link := links.CampaignTestUnsubscribe(4)
	if !strings.Contains(link, PathCampaignTestUnsubscribe) {
		t.Fatalf("link %s", link)
	}
	if rr := get(h, strings.TrimPrefix(link, "https://mcp.example")); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Confirmar la baja") {
		t.Fatalf("GET: %d %s", rr.Code, rr.Body.String())
	}
	rr := post(h, PathCampaignTestUnsubscribe, url.Values{"t": {tokenOf(t, link)}}, nil)
	if rr.Code != http.StatusOK || len(f.unsubbed) != 0 || !strings.Contains(rr.Body.String(), "prueba") {
		t.Fatalf("POST: %d %v %s", rr.Code, f.unsubbed, rr.Body.String())
	}
	if rr := post(h, PathCampaignUnsubscribe, url.Values{"t": {tokenOf(t, link)}}, nil); rr.Code != http.StatusNotFound || len(f.unsubbed) != 0 {
		t.Fatalf("el link de la prueba no sirve para la baja real: %d", rr.Code)
	}
}
