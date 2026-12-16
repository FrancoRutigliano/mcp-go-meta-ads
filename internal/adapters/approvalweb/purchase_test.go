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

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
)

type fakePurchase struct {
	tpl      purchasemail.Template
	approved []int64
	stopped  []int64
	unsubbed []int64
}

func (f *fakePurchase) GetTemplate(_ context.Context, id int64) (purchasemail.Template, error) {
	if id != f.tpl.ID {
		return purchasemail.Template{}, domain.NewError(domain.KindNotFound, "fake", fmt.Errorf("no existe %d", id))
	}
	return f.tpl, nil
}

func (f *fakePurchase) Approve(_ context.Context, id int64, proof string) (purchasemail.Template, error) {
	if proof != goodCode {
		return purchasemail.Template{}, fmt.Errorf("%w: código incorrecto o vencido", registryapp.ErrApprovalUnverified)
	}
	f.approved = append(f.approved, id)
	return f.tpl.Approved("franco", testNow), nil
}

func (f *fakePurchase) Stop(_ context.Context, id int64, proof string) (purchasemail.Template, error) {
	if proof != goodCode {
		return purchasemail.Template{}, fmt.Errorf("%w: código incorrecto o vencido", registryapp.ErrApprovalUnverified)
	}
	f.stopped = append(f.stopped, id)
	return f.tpl.Stopped("franco", testNow), nil
}

func (f *fakePurchase) Unsubscribe(_ context.Context, id int64) (string, error) {
	f.unsubbed = append(f.unsubbed, id)
	return "ana@example.com", nil
}

func (f *fakePurchase) Preview(t purchasemail.Template) (template.HTML, error) {
	return template.HTML(`<div class="preview">` + template.HTMLEscapeString(t.Body) + `</div>`), nil //nolint:gosec
}

func newPurchaseHandler(t *testing.T, p *fakePurchase) (http.Handler, Links) {
	t.Helper()
	signer := newTestSigner(t, testNow)
	h := NewHandler(signer, &fakeRegistry{}, "https://mcp.example", slog.New(slog.NewTextHandler(io.Discard, nil)), WithPurchaseMail(p))
	return h, NewLinks("https://mcp.example", signer)
}

func pendingTemplate() purchasemail.Template {
	return purchasemail.Template{ID: 4, Subject: "¡Gracias <3!", Body: "Gracias por <comprar>", Status: purchasemail.TemplatePending, CreatedAt: testNow}
}

func TestPurchaseTemplatePage_ShowsAndActivates(t *testing.T) {
	p := &fakePurchase{tpl: pendingTemplate()}
	h, links := newPurchaseHandler(t, p)
	link, _ := links.PurchaseTemplate(4)
	path := strings.TrimPrefix(link, "https://mcp.example")

	rr := get(h, path)
	body := rr.Body.String()
	for _, want := range []string{"¡Gracias &lt;3!", "Gracias por &lt;comprar&gt;", "10 % para la próxima compra", "30 días", "Aprobar y activar"} {
		if !strings.Contains(body, want) {
			t.Errorf("falta %q en la página", want)
		}
	}
	if rr.Code != http.StatusOK || len(p.approved) != 0 {
		t.Fatalf("código = %d, aprobadas = %v", rr.Code, p.approved)
	}

	bad := post(h, PathPurchaseTemplate, url.Values{"t": {tokenOf(t, link)}, "code": {"000000"}}, nil)
	if bad.Code == http.StatusOK || len(p.approved) != 0 {
		t.Fatalf("con código malo: %d %v", bad.Code, p.approved)
	}
	ok := post(h, PathPurchaseTemplate, url.Values{"t": {tokenOf(t, link)}, "code": {goodCode}}, nil)
	if ok.Code != http.StatusOK || len(p.approved) != 1 || !strings.Contains(ok.Body.String(), "Activado") {
		t.Fatalf("activar: %d %v %s", ok.Code, p.approved, ok.Body.String())
	}
}

func TestPurchaseStopPage(t *testing.T) {
	tpl := pendingTemplate().Approved("franco", testNow)
	p := &fakePurchase{tpl: tpl}
	h, links := newPurchaseHandler(t, p)
	link, _ := links.PurchaseStop(4)

	if rr := get(h, strings.TrimPrefix(link, "https://mcp.example")); !strings.Contains(rr.Body.String(), "Apagar") ||
		!strings.Contains(rr.Body.String(), "Activa desde") {
		t.Fatalf("página: %s", rr.Body.String())
	}
	rr := post(h, PathPurchaseStop, url.Values{"t": {tokenOf(t, link)}, "code": {goodCode}}, nil)
	if rr.Code != http.StatusOK || len(p.stopped) != 1 || !strings.Contains(rr.Body.String(), "Apagado") {
		t.Fatalf("apagar: %d %v", rr.Code, p.stopped)
	}
}

func TestPurchasePages_RejectWrongLinkAndClosedTemplate(t *testing.T) {
	p := &fakePurchase{tpl: pendingTemplate()}
	h, links := newPurchaseHandler(t, p)

	activate, _ := links.PurchaseTemplate(4)
	// Un link de activar no sirve para apagar.
	if rr := post(h, PathPurchaseStop, url.Values{"t": {tokenOf(t, activate)}, "code": {goodCode}}, nil); rr.Code != http.StatusNotFound {
		t.Fatalf("link cruzado: %d", rr.Code)
	}
	// Apagar una plantilla que no está activa no muestra el formulario ni llama al servicio.
	stop, _ := links.PurchaseStop(4)
	rr := post(h, PathPurchaseStop, url.Values{"t": {tokenOf(t, stop)}, "code": {goodCode}}, nil)
	if len(p.stopped) != 0 || strings.Contains(rr.Body.String(), "<form") {
		t.Fatalf("apagó una pendiente: %v", p.stopped)
	}
	missing, _ := links.PurchaseTemplate(99)
	if rr := get(h, strings.TrimPrefix(missing, "https://mcp.example")); rr.Code != http.StatusNotFound {
		t.Fatalf("inexistente: %d", rr.Code)
	}
}

func TestPurchaseUnsubscribe(t *testing.T) {
	p := &fakePurchase{tpl: pendingTemplate()}
	h, links := newPurchaseHandler(t, p)
	link := links.PurchaseUnsubscribe(31)

	if rr := get(h, strings.TrimPrefix(link, "https://mcp.example")); rr.Code != http.StatusOK || len(p.unsubbed) != 0 {
		t.Fatalf("GET: %d %v", rr.Code, p.unsubbed)
	}
	rr := post(h, PathPurchaseUnsubscribe, url.Values{"t": {tokenOf(t, link)}}, nil)
	if rr.Code != http.StatusOK || len(p.unsubbed) != 1 || p.unsubbed[0] != 31 {
		t.Fatalf("POST: %d %v", rr.Code, p.unsubbed)
	}
	// El link de baja del mail de carrito no sirve acá.
	cart := links.Unsubscribe(31)
	if rr := post(h, PathPurchaseUnsubscribe, url.Values{"t": {tokenOf(t, cart)}}, nil); rr.Code != http.StatusNotFound {
		t.Fatalf("link de otra baja: %d", rr.Code)
	}
}
