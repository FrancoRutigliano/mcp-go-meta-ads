package approvalweb

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

const goodCode = "123456"

type fakeRegistry struct {
	rec         registry.Recommendation
	guard       registry.SpendGuard
	approvedIDs []int64
	caps        []domain.Money
	proofs      []string
}

func (f *fakeRegistry) GetRecommendation(_ context.Context, id int64) (registry.Recommendation, error) {
	if id != f.rec.ID {
		return registry.Recommendation{}, domain.NewError(domain.KindNotFound, "fake", fmt.Errorf("no existe %d", id))
	}
	return f.rec, nil
}

func (f *fakeRegistry) ApproveRecommendation(_ context.Context, id int64, _ string, proof string) (registry.Recommendation, error) {
	f.proofs = append(f.proofs, proof)
	if proof != goodCode {
		return registry.Recommendation{}, fmt.Errorf("%w: código incorrecto o vencido", registryapp.ErrApprovalUnverified)
	}
	f.approvedIDs = append(f.approvedIDs, id)
	out := f.rec
	out.Status = registry.StatusApproved
	return out, nil
}

func (f *fakeRegistry) PeekSpendGuard(context.Context) (registry.SpendGuard, bool, error) {
	return f.guard, f.guard.DailyCap.Cents > 0, nil
}

func (f *fakeRegistry) SetDailyCap(_ context.Context, cap domain.Money, _ string, proof string) (registry.SpendGuard, error) {
	f.proofs = append(f.proofs, proof)
	if proof != goodCode {
		return registry.SpendGuard{}, fmt.Errorf("%w: código incorrecto o vencido", registryapp.ErrApprovalUnverified)
	}
	f.caps = append(f.caps, cap)
	out := f.guard
	out.DailyCap = cap
	return out, nil
}

var testNow = time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC)

func sampleRecommendation() registry.Recommendation {
	cost := domain.MoneyFromPesos(2000)
	return registry.Recommendation{
		ID: 42, CreatedAt: testNow.Add(-time.Hour), TargetType: registry.TargetCampaign, TargetID: "6894648353263",
		Type: registry.TypeBudgetUp, Variable: registry.VariableBudget, MainValue: "8000.00",
		Hypothesis: "Sube el CTR <script>alert(1)</script>", ExpectedEffect: "CPA -15 %",
		CostEstimate: &cost, Status: registry.StatusProposed,
	}
}

func newTestHandler(t *testing.T, reg *fakeRegistry) (http.Handler, *Signer) {
	t.Helper()
	signer := newTestSigner(t, testNow)
	return NewHandler(signer, reg, "https://mcp.example", slog.New(slog.NewTextHandler(io.Discard, nil))), signer
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "https://mcp.example"+path, nil))
	return rr
}

func post(h http.Handler, path string, form url.Values, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "https://mcp.example"+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://mcp.example")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestApprovePageShowsRecommendationWithSafeHeaders(t *testing.T) {
	reg := &fakeRegistry{rec: sampleRecommendation()}
	h, signer := newTestHandler(t, reg)
	token, _ := signer.Sign(SubjectRecommendation, 42)

	rr := get(h, PathApprove+"?t="+token)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{"#42", "6894648353263", "Subir presupuesto", "$8.000", "$2.000", "CPA -15 %", `name="code"`, `autocomplete="one-time-code"`} {
		if !strings.Contains(body, want) {
			t.Errorf("falta %q en la página", want)
		}
	}
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Error("la hipótesis tiene que salir escapada")
	}
	headers := map[string]string{
		"Cache-Control": "no-store",
		// same-origin y no no-referrer: con no-referrer el navegador manda
		// Origin: null en el POST y sameOrigin lo rechaza (pasó en producción).
		"Referrer-Policy":            "same-origin",
		"X-Frame-Options":            "DENY",
		"X-Content-Type-Options":     "nosniff",
		"Content-Security-Policy":    "default-src 'none'",
		"Strict-Transport-Security":  "max-age=",
		"Cross-Origin-Opener-Policy": "same-origin",
		"Permissions-Policy":         "camera=()",
	}
	for k, want := range headers {
		if got := rr.Header().Get(k); !strings.Contains(got, want) {
			t.Errorf("%s = %q, quería que contenga %q", k, got, want)
		}
	}
	if len(reg.proofs) != 0 {
		t.Error("ver la página no puede aprobar nada")
	}
}

func TestApprovePageRejectsBadLinks(t *testing.T) {
	reg := &fakeRegistry{rec: sampleRecommendation()}
	h, signer := newTestHandler(t, reg)
	capToken, _ := signer.Sign(SubjectDailyCap, 0)
	missingToken, _ := signer.Sign(SubjectRecommendation, 7)
	old, _ := NewSigner(testKey, time.Hour, fixedClock(testNow.Add(-2*time.Hour)))
	expired, _ := old.Sign(SubjectRecommendation, 42)

	tests := []struct {
		name, token string
		status      int
		want        string
	}{
		{"sin token", "", http.StatusNotFound, "no es válido"},
		{"firmado por otro", "abc.def", http.StatusNotFound, "no es válido"},
		{"link del tope", capToken, http.StatusNotFound, "no es válido"},
		{"vencido", expired, http.StatusGone, "venció"},
		{"recomendación inexistente", missingToken, http.StatusNotFound, "no existe"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := get(h, PathApprove+"?t="+tt.token)
			if rr.Code != tt.status || !strings.Contains(rr.Body.String(), tt.want) {
				t.Errorf("status %d, cuerpo sin %q:\n%s", rr.Code, tt.want, rr.Body.String())
			}
		})
	}
}

func TestApprovePageWithoutFormWhenNotPending(t *testing.T) {
	rec := sampleRecommendation()
	rec.Status = registry.StatusApproved
	h, signer := newTestHandler(t, &fakeRegistry{rec: rec})
	token, _ := signer.Sign(SubjectRecommendation, 42)

	body := get(h, PathApprove+"?t="+token).Body.String()

	if strings.Contains(body, `name="code"`) || !strings.Contains(body, "ya está aprobada") {
		t.Errorf("una recomendación ya aprobada no tiene que pedir código:\n%s", body)
	}
}

func TestApproveWithCorrectCode(t *testing.T) {
	reg := &fakeRegistry{rec: sampleRecommendation()}
	h, signer := newTestHandler(t, reg)
	token, _ := signer.Sign(SubjectRecommendation, 42)

	rr := post(h, PathApprove, url.Values{"t": {token}, "code": {" " + goodCode + " "}}, nil)

	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Aprobada") {
		t.Fatalf("status %d:\n%s", rr.Code, rr.Body.String())
	}
	if len(reg.approvedIDs) != 1 || reg.approvedIDs[0] != 42 {
		t.Errorf("aprobadas = %v", reg.approvedIDs)
	}
}

func TestApproveWithWrongCodeShowsFormAgain(t *testing.T) {
	reg := &fakeRegistry{rec: sampleRecommendation()}
	h, signer := newTestHandler(t, reg)
	token, _ := signer.Sign(SubjectRecommendation, 42)

	rr := post(h, PathApprove, url.Values{"t": {token}, "code": {"000000"}}, nil)

	body := rr.Body.String()
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(body, "código incorrecto") || !strings.Contains(body, `name="code"`) {
		t.Errorf("status %d:\n%s", rr.Code, body)
	}
	if len(reg.approvedIDs) != 0 {
		t.Error("un código incorrecto no aprueba")
	}
}

func TestPostRejectsCrossSiteRequests(t *testing.T) {
	reg := &fakeRegistry{rec: sampleRecommendation()}
	h, signer := newTestHandler(t, reg)
	token, _ := signer.Sign(SubjectRecommendation, 42)
	form := url.Values{"t": {token}, "code": {goodCode}}

	tests := []struct {
		name    string
		headers map[string]string
	}{
		{"otro sitio", map[string]string{"Sec-Fetch-Site": "cross-site"}},
		{"origen distinto", map[string]string{"Origin": "https://malo.example"}},
		{"mismo host sin TLS", map[string]string{"Origin": "http://mcp.example"}},
		{"origen nulo", map[string]string{"Origin": "null"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if rr := post(h, PathApprove, form, tt.headers); rr.Code != http.StatusForbidden {
				t.Errorf("status = %d, quería 403", rr.Code)
			}
		})
	}
	if len(reg.proofs) != 0 {
		t.Error("un pedido de otro sitio no puede llegar al verificador")
	}
}

func TestPostRejectsBadLinkBeforeCheckingCode(t *testing.T) {
	reg := &fakeRegistry{rec: sampleRecommendation()}
	h, _ := newTestHandler(t, reg)

	rr := post(h, PathApprove, url.Values{"t": {"abc.def"}, "code": {goodCode}}, nil)

	if rr.Code != http.StatusNotFound || len(reg.proofs) != 0 {
		t.Errorf("status %d, códigos probados %v", rr.Code, reg.proofs)
	}
}

func TestDailyCapPageAndSubmit(t *testing.T) {
	reg := &fakeRegistry{guard: registry.SpendGuard{Date: "2026-12-12", DailyCap: domain.MoneyFromPesos(4000), SpentToday: domain.MoneyFromPesos(1500)}}
	h, signer := newTestHandler(t, reg)
	token, _ := signer.Sign(SubjectDailyCap, 0)

	page := get(h, PathDailyCap+"?t="+token)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "$4.000") || !strings.Contains(page.Body.String(), `name="amount"`) {
		t.Fatalf("status %d:\n%s", page.Code, page.Body.String())
	}

	rr := post(h, PathDailyCap, url.Values{"t": {token}, "amount": {"6.000"}, "code": {goodCode}}, nil)

	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "$6.000") {
		t.Fatalf("status %d:\n%s", rr.Code, rr.Body.String())
	}
	if len(reg.caps) != 1 || reg.caps[0] != domain.MoneyFromPesos(6000) {
		t.Errorf("topes = %v", reg.caps)
	}
}

func TestDailyCapRejectsBadAmountsWithoutCheckingCode(t *testing.T) {
	reg := &fakeRegistry{}
	h, signer := newTestHandler(t, reg)
	token, _ := signer.Sign(SubjectDailyCap, 0)

	for _, amount := range []string{"", "seis mil", "0", "-100", "6.5", "1e9"} {
		t.Run(amount, func(t *testing.T) {
			rr := post(h, PathDailyCap, url.Values{"t": {token}, "amount": {amount}, "code": {goodCode}}, nil)
			if rr.Code != http.StatusUnprocessableEntity {
				t.Errorf("status = %d, quería 422", rr.Code)
			}
		})
	}
	if len(reg.proofs) != 0 {
		t.Errorf("un monto inválido no puede gastar un intento de código: %v", reg.proofs)
	}
}

func TestDailyCapRejectsRecommendationLink(t *testing.T) {
	h, signer := newTestHandler(t, &fakeRegistry{rec: sampleRecommendation()})
	token, _ := signer.Sign(SubjectRecommendation, 42)

	if rr := get(h, PathDailyCap+"?t="+token); rr.Code != http.StatusNotFound {
		t.Errorf("status = %d, quería 404", rr.Code)
	}
}

func TestUnsupportedMethod(t *testing.T) {
	h, _ := newTestHandler(t, &fakeRegistry{})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPut, "https://mcp.example"+PathApprove, nil))

	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d", rr.Code)
	}
}

func TestParsePesos(t *testing.T) {
	tests := []struct {
		in    string
		cents int64
		ok    bool
	}{
		{"6000", 600000, true},
		{"6.000", 600000, true},
		{"$ 12.500", 1250000, true},
		{"6000,50", 600050, true},
		{"1.000.000", 100000000, true},
		{"1.000.001", 0, false},
		{"99999999999999999999", 0, false},
		{"6.5", 0, false},
		{"0", 0, false},
		{"", 0, false},
		{"6,555", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := parsePesos(tt.in)
			if (err == nil) != tt.ok || (tt.ok && got.Cents != tt.cents) {
				t.Errorf("parsePesos(%q) = %v, %v", tt.in, got, err)
			}
		})
	}
}

func TestLinksBuildFullURLs(t *testing.T) {
	signer := newTestSigner(t, testNow)
	links := NewLinks("https://mcp.example/", signer)

	recURL, expires := links.Recommendation(42)
	capURL, _ := links.DailyCap()

	if !strings.HasPrefix(recURL, "https://mcp.example"+PathApprove+"?t=") || !expires.Equal(testNow.Add(time.Hour)) {
		t.Errorf("link de aprobación = %q, vence %v", recURL, expires)
	}
	if !strings.HasPrefix(capURL, "https://mcp.example"+PathDailyCap+"?t=") {
		t.Errorf("link del tope = %q", capURL)
	}
	u, _ := url.Parse(recURL)
	if l, err := signer.Verify(u.Query().Get("t")); err != nil || l.ID != 42 {
		t.Errorf("el link no verifica: %+v %v", l, err)
	}
}
