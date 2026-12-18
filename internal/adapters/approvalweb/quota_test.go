package approvalweb

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/app/mailquotaapp"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
)

type fakeQuota struct {
	current mailquota.Settings
	saved   []mailquota.Settings
}

func (f *fakeQuota) Status(context.Context) (mailquotaapp.Status, error) {
	u := mailquota.Usage{Day: map[mailquota.Kind]int{mailquota.KindCampaign: 40, mailquota.KindRecovery: 3}, Month: 400}
	return mailquotaapp.Status{Settings: f.current, Report: f.current.Report(u)}, nil
}

func (f *fakeQuota) Update(_ context.Context, s mailquota.Settings, proof string) (mailquota.Settings, error) {
	if err := s.Validate(); err != nil {
		return mailquota.Settings{}, domain.NewError(domain.KindInvalidInput, "fake", err)
	}
	if proof != goodCode {
		return mailquota.Settings{}, fmt.Errorf("%w: código incorrecto o vencido", registryapp.ErrApprovalUnverified)
	}
	f.saved = append(f.saved, s)
	return s, nil
}

func newQuotaHandler(t *testing.T, q *fakeQuota) (http.Handler, Links) {
	t.Helper()
	signer := newTestSigner(t, testNow)
	h := NewHandler(signer, &fakeRegistry{}, "https://mcp.example", slog.New(slog.NewTextHandler(io.Discard, nil)), WithMailQuota(q))
	return h, NewLinks("https://mcp.example", signer)
}

func quotaForm(token, code string) url.Values {
	return url.Values{"t": {token}, "code": {code},
		"plan_monthly": {"50.000"}, "plan_daily": {"0"}, "daily_total": {"1700"},
		"reserve_carrito": {"100"}, "cap_carrito": {"150"},
		"reserve_post_compra": {"30"}, "cap_post_compra": {"50"},
		"reserve_campana": {"0"}, "cap_campana": {"1500"},
		"reserve_prueba": {"0"}, "cap_prueba": {"20"},
	}
}

func TestMailQuotaPage_ShowsCurrentAndUsage(t *testing.T) {
	q := &fakeQuota{current: mailquota.Defaults(mailquota.InitialCaps{Recovery: 100, Purchase: 30, Campaign: 90})}
	h, links := newQuotaHandler(t, q)
	link, _ := links.MailQuota()

	rr := get(h, strings.TrimPrefix(link, "https://mcp.example"))
	body := rr.Body.String()
	if rr.Code != http.StatusOK {
		t.Fatalf("código = %d", rr.Code)
	}
	for _, want := range []string{"Cupos de mails", "Carritos abandonados", "Campañas", `name="cap_campana" inputmode="numeric" value="90"`,
		`name="reserve_carrito" inputmode="numeric" value="100"`, "40 de 90", "400", "Guardar cupos"} {
		if !strings.Contains(body, want) {
			t.Errorf("falta %q en la página", want)
		}
	}
}

func TestMailQuotaPage_SavesWithCode(t *testing.T) {
	q := &fakeQuota{current: mailquota.Defaults(mailquota.InitialCaps{Recovery: 100, Purchase: 30, Campaign: 90})}
	h, links := newQuotaHandler(t, q)
	link, _ := links.MailQuota()
	token := tokenOf(t, link)

	if rr := post(h, PathMailQuota, quotaForm(token, "000000"), nil); rr.Code == http.StatusOK || len(q.saved) != 0 {
		t.Fatalf("con código malo: %d %v", rr.Code, q.saved)
	}
	rr := post(h, PathMailQuota, quotaForm(token, goodCode), nil)
	if rr.Code != http.StatusOK || len(q.saved) != 1 {
		t.Fatalf("guardar: %d %s", rr.Code, rr.Body.String())
	}
	got := q.saved[0]
	if got.PlanMonthly != 50000 || got.DailyTotal != 1700 || got.Limits[mailquota.KindCampaign].Cap != 1500 ||
		got.Limits[mailquota.KindRecovery] != (mailquota.Limit{Reserve: 100, Cap: 150}) {
		t.Fatalf("se guardó mal: %+v", got)
	}
	if !strings.Contains(rr.Body.String(), "Cupos guardados") {
		t.Fatalf("respuesta: %s", rr.Body.String())
	}
}

func TestMailQuotaPage_RejectsBadInputKeepingWhatWasTyped(t *testing.T) {
	q := &fakeQuota{current: mailquota.Defaults(mailquota.InitialCaps{Recovery: 100, Purchase: 30, Campaign: 90})}
	h, links := newQuotaHandler(t, q)
	link, _ := links.MailQuota()
	token := tokenOf(t, link)

	notNumber := quotaForm(token, goodCode)
	notNumber.Set("cap_campana", "mil")
	rr := post(h, PathMailQuota, notNumber, nil)
	if rr.Code != http.StatusUnprocessableEntity || len(q.saved) != 0 || !strings.Contains(rr.Body.String(), `value="mil"`) {
		t.Fatalf("número malo: %d %s", rr.Code, rr.Body.String())
	}
	for _, typed := range []string{"1.5", "1.50", "15.00", ".500", "1..500"} {
		decimal := quotaForm(token, goodCode)
		decimal.Set("cap_campana", typed)
		rr = post(h, PathMailQuota, decimal, nil)
		if rr.Code != http.StatusUnprocessableEntity || len(q.saved) != 0 {
			t.Fatalf("%q no es un número de mails: %d", typed, rr.Code)
		}
	}
	tooMuch := quotaForm(token, goodCode)
	tooMuch.Set("reserve_campana", "1700") // más guardado que su tope
	rr = post(h, PathMailQuota, tooMuch, nil)
	if rr.Code != http.StatusUnprocessableEntity || len(q.saved) != 0 || !strings.Contains(rr.Body.String(), "lo reservado (1700)") {
		t.Fatalf("reservas de más: %d %s", rr.Code, rr.Body.String())
	}
}

func TestMailQuotaPage_RejectsOtherLinks(t *testing.T) {
	q := &fakeQuota{current: mailquota.Defaults(mailquota.InitialCaps{Recovery: 1, Purchase: 1, Campaign: 1})}
	h, links := newQuotaHandler(t, q)
	capLink, _ := links.DailyCap()
	if rr := post(h, PathMailQuota, quotaForm(tokenOf(t, capLink), goodCode), nil); rr.Code != http.StatusNotFound || len(q.saved) != 0 {
		t.Fatalf("link del tope de gasto: %d", rr.Code)
	}
}
