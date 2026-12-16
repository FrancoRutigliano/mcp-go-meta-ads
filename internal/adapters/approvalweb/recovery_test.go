package approvalweb

import (
	"context"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

type fakeRecovery struct {
	email     recovery.Email
	approved  []int64
	unsubbed  []int64
	approveTo recovery.Status
}

func (f *fakeRecovery) Get(_ context.Context, id int64) (recovery.Email, error) {
	if id != f.email.ID {
		return recovery.Email{}, domain.NewError(domain.KindNotFound, "fake", fmt.Errorf("no existe %d", id))
	}
	return f.email, nil
}

func (f *fakeRecovery) Approve(_ context.Context, id int64, proof string) (recovery.Email, error) {
	if proof != goodCode {
		return recovery.Email{}, fmt.Errorf("%w: código incorrecto o vencido", registryapp.ErrApprovalUnverified)
	}
	f.approved = append(f.approved, id)
	out := f.email.WithStatus(f.approveTo, "el carrito ya se convirtió en compra")
	return out, nil
}

func (f *fakeRecovery) Unsubscribe(_ context.Context, id int64) (string, error) {
	f.unsubbed = append(f.unsubbed, id)
	return f.email.To, nil
}

// Preview devuelve el cuerpo escapado, como haría la plantilla real.
func (f *fakeRecovery) Preview(e recovery.Email) (template.HTML, error) {
	return template.HTML(`<div class="preview">` + template.HTMLEscapeString(e.Body) + `</div>`), nil //nolint:gosec
}

func sampleEmail() recovery.Email {
	return recovery.Email{ID: 9, CheckoutID: 2152738147, To: "ana@example.com", ContactName: "Ana <b>",
		Subject: "Tus aros te esperan", Body: "Hola Ana,\nvolvé: https://tienda/c", CouponPercent: 10,
		CheckoutTotal: 2990000, Items: []recovery.Item{{Name: "Aros Flor rojo", Variant: "Rojo", Quantity: 1}}, Status: recovery.StatusPending, CreatedAt: testNow}
}

func newRecoveryHandler(t *testing.T, rec *fakeRecovery) (http.Handler, Links) {
	t.Helper()
	signer := newTestSigner(t, testNow)
	h := NewHandler(signer, &fakeRegistry{}, "https://mcp.example", slog.New(slog.NewTextHandler(io.Discard, nil)), WithRecovery(rec))
	return h, NewLinks("https://mcp.example", signer)
}

func tokenOf(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("t")
}

func TestApproveEmailPage_ShowsRecipientSubjectBodyAndCouponEscaped(t *testing.T) {
	rec := &fakeRecovery{email: sampleEmail()}
	h, links := newRecoveryHandler(t, rec)
	link, _ := links.RecoveryEmail(9)

	rr := get(h, strings.TrimPrefix(link, "https://mcp.example"))

	body := rr.Body.String()
	for _, want := range []string{"ana@example.com", "Tus aros te esperan", "volvé: https://tienda/c", "10 % con el código ANA10: se crea en Tiendanube cuando aprobás", "29.900 pesos", "Aros Flor rojo (Rojo)", "Ana &lt;b&gt;", `<div class="preview">`} {
		if !strings.Contains(body, want) {
			t.Errorf("falta %q en la página", want)
		}
	}
	if rr.Code != http.StatusOK || len(rec.approved) != 0 {
		t.Fatalf("código = %d, aprobados = %v", rr.Code, rec.approved)
	}
}

func TestApproveEmailPage_PostWithCodeSendsAndReportsOutcome(t *testing.T) {
	rec := &fakeRecovery{email: sampleEmail(), approveTo: recovery.StatusSkipped}
	h, links := newRecoveryHandler(t, rec)
	link, _ := links.RecoveryEmail(9)
	form := url.Values{"t": {tokenOf(t, link)}, "code": {goodCode}}

	rr := post(h, PathRecoveryEmail, form, nil)

	if rr.Code != http.StatusOK || len(rec.approved) != 1 || !strings.Contains(rr.Body.String(), "ya se convirtió en compra") {
		t.Fatalf("código = %d, cuerpo = %s", rr.Code, rr.Body.String())
	}
}

func TestApproveEmailPage_WrongCodeAndWrongLink(t *testing.T) {
	rec := &fakeRecovery{email: sampleEmail()}
	h, links := newRecoveryHandler(t, rec)
	link, _ := links.RecoveryEmail(9)
	if rr := post(h, PathRecoveryEmail, url.Values{"t": {tokenOf(t, link)}, "code": {"000000"}}, nil); rr.Code != http.StatusUnprocessableEntity || len(rec.approved) != 0 {
		t.Fatalf("código incorrecto: %d", rr.Code)
	}
	// Un link de recomendación no sirve para aprobar un mail, ni uno de baja.
	recLink, _ := links.Recommendation(9)
	if rr := get(h, PathRecoveryEmail+"?t="+url.QueryEscape(tokenOf(t, recLink))); rr.Code != http.StatusNotFound {
		t.Fatalf("link de otra cosa: %d", rr.Code)
	}
	if rr := get(h, PathRecoveryEmail+"?t="+url.QueryEscape(tokenOf(t, links.Unsubscribe(9)))); rr.Code != http.StatusNotFound {
		t.Fatalf("link de baja: %d", rr.Code)
	}
}

func TestUnsubscribe_GetAsksAndPostUnsubscribesIncludingOneClick(t *testing.T) {
	rec := &fakeRecovery{email: sampleEmail()}
	h, links := newRecoveryHandler(t, rec)
	link := links.Unsubscribe(9)
	path := strings.TrimPrefix(link, "https://mcp.example")

	if rr := get(h, path); rr.Code != http.StatusOK || len(rec.unsubbed) != 0 {
		t.Fatalf("GET no da de baja: %d %v", rr.Code, rec.unsubbed)
	}
	// Pedido de un clic: POST a la misma URL, sin Origin, con el cuerpo del RFC 8058.
	req := httptest.NewRequest(http.MethodPost, link, strings.NewReader("List-Unsubscribe=One-Click"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || len(rec.unsubbed) != 1 || rec.unsubbed[0] != 9 {
		t.Fatalf("baja de un clic: %d %v", rr.Code, rec.unsubbed)
	}
}

func TestUnsubscribeLink_OutlivesApprovalLinks(t *testing.T) {
	signer := newTestSigner(t, testNow)
	links := NewLinks("https://mcp.example", signer)
	later := newTestSigner(t, testNow.AddDate(1, 0, 0))
	if _, err := later.Verify(tokenOf(t, links.Unsubscribe(9))); err != nil {
		t.Fatalf("el link de baja tiene que andar un año después: %v", err)
	}
}

func TestApproveEmailPage_ShowsWhyAFailedMailDidNotGoOut(t *testing.T) {
	e := sampleEmail().WithStatus(recovery.StatusFailed, "el proveedor de mail rechazó el envío (403): dominio <sin verificar>")
	h, links := newRecoveryHandler(t, &fakeRecovery{email: e})
	link, _ := links.RecoveryEmail(9)

	body := get(h, strings.TrimPrefix(link, "https://mcp.example")).Body.String()

	if !strings.Contains(body, "no se pudo mandar") || !strings.Contains(body, "Motivo: el proveedor de mail rechazó el envío (403): dominio &lt;sin verificar&gt;") {
		t.Fatalf("falta el motivo en la página:\n%s", body)
	}
	if strings.Contains(body, "Aprobar y mandar") {
		t.Fatal("un mail fallido no se puede aprobar de nuevo")
	}
}
