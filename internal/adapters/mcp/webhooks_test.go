package mcp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/customer"
)

const testAppSecret = "app-secret"

type fakeRedactor struct {
	got       []customer.Redaction
	storeGone bool
	err       error
}

func (f *fakeRedactor) Redact(_ context.Context, r customer.Redaction) error {
	if err := r.Validate(); err != nil {
		return domain.NewError(domain.KindInvalidInput, "test", err)
	}
	f.got = append(f.got, r)
	return f.err
}

func (f *fakeRedactor) RedactStore(context.Context) error {
	f.storeGone = true
	return f.err
}

func sign(body string) []byte {
	mac := hmac.New(sha256.New, []byte(testAppSecret))
	mac.Write([]byte(body))
	return mac.Sum(nil)
}

func privacyRouter(red *fakeRedactor) http.Handler {
	return NewRouter(RouterConfig{
		Endpoint: "/mcp", MCPHandler: http.NotFoundHandler(), Auth: AuthConfig{StaticToken: "secreto"},
		StorePrivacy: &StorePrivacy{Secret: testAppSecret, StoreID: "1659303", Redactor: red},
	})
}

func postPrivacy(h http.Handler, topic, body, signature string) int {
	req := httptest.NewRequest(http.MethodPost, "/webhooks/tiendanube/"+topic, strings.NewReader(body))
	if signature != "" {
		req.Header.Set("x-linkedstore-hmac-sha256", signature)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

const redactBody = `{"store_id":1659303,"customer":{"id":"77","email":"Ana@x.com","phone":"1"},"orders_to_redact":[5,6]}`

func TestPrivacyWebhookRedactsCustomerWithValidSignature(t *testing.T) {
	red := &fakeRedactor{}
	code := postPrivacy(privacyRouter(red), "customers-redact", redactBody, hex.EncodeToString(sign(redactBody)))
	if code != http.StatusOK || len(red.got) != 1 {
		t.Fatalf("code = %d, borrados = %+v", code, red.got)
	}
	got := red.got[0]
	if got.CustomerID != 77 || got.Email != "Ana@x.com" || len(got.OrderIDs) != 2 || got.OrderIDs[1] != 6 {
		t.Fatalf("borrado = %+v", got)
	}
}

func TestPrivacyWebhookAcceptsBase64Signature(t *testing.T) {
	red := &fakeRedactor{}
	code := postPrivacy(privacyRouter(red), "customers-redact", redactBody, base64.StdEncoding.EncodeToString(sign(redactBody)))
	if code != http.StatusOK || len(red.got) != 1 {
		t.Fatalf("code = %d", code)
	}
}

func TestPrivacyWebhookRejectsBadOrMissingSignature(t *testing.T) {
	red := &fakeRedactor{}
	h := privacyRouter(red)
	other := hmac.New(sha256.New, []byte("otra"))
	other.Write([]byte(redactBody))
	for name, sig := range map[string]string{
		"sin firma":            "",
		"firma de otra clave":  hex.EncodeToString(other.Sum(nil)),
		"firma de otro cuerpo": hex.EncodeToString(sign(`{"store_id":1}`)),
		"basura":               "zzz",
	} {
		if code := postPrivacy(h, "customers-redact", redactBody, sig); code != http.StatusUnauthorized {
			t.Fatalf("%s: code = %d", name, code)
		}
	}
	if len(red.got) != 0 {
		t.Fatal("borró sin firma válida")
	}
}

func TestPrivacyWebhookStoreRedactAndOtherStore(t *testing.T) {
	red := &fakeRedactor{}
	h := privacyRouter(red)
	other := `{"store_id":1,"customer":{"id":77}}`
	if code := postPrivacy(h, "customers-redact", other, hex.EncodeToString(sign(other))); code != http.StatusOK || len(red.got) != 0 {
		t.Fatalf("otra tienda: %d %+v", code, red.got)
	}
	body := `{"store_id":"1659303"}`
	if code := postPrivacy(h, "store-redact", body, hex.EncodeToString(sign(body))); code != http.StatusOK || !red.storeGone {
		t.Fatalf("tienda: %d %v", code, red.storeGone)
	}
}

func TestPrivacyWebhookDataRequestOnlyLogs(t *testing.T) {
	red := &fakeRedactor{}
	body := `{"store_id":1659303,"customer":{"id":77},"data_request":{"id":9}}`
	if code := postPrivacy(privacyRouter(red), "customers-data-request", body, hex.EncodeToString(sign(body))); code != http.StatusOK {
		t.Fatalf("code = %d", code)
	}
	if len(red.got) != 0 || red.storeGone {
		t.Fatal("un pedido de datos no borra nada")
	}
}

func TestPrivacyWebhookErrors(t *testing.T) {
	red := &fakeRedactor{err: errors.New("db caída")}
	h := privacyRouter(red)
	if code := postPrivacy(h, "customers-redact", redactBody, hex.EncodeToString(sign(redactBody))); code != http.StatusInternalServerError {
		t.Fatalf("db caída: %d", code)
	}
	bad := `{"store_id":`
	if code := postPrivacy(h, "customers-redact", bad, hex.EncodeToString(sign(bad))); code != http.StatusBadRequest {
		t.Fatalf("JSON roto: %d", code)
	}
	big := strings.Repeat("a", maxWebhookBody+1)
	if code := postPrivacy(h, "customers-redact", big, hex.EncodeToString(sign(big))); code != http.StatusBadRequest {
		t.Fatalf("cuerpo grande: %d", code)
	}
	if code := postPrivacy(h, "otro", "{}", ""); code != http.StatusNotFound {
		t.Fatalf("tema desconocido: %d", code)
	}
}

func TestPrivacyWebhookWithoutCustomerIsConfirmed(t *testing.T) {
	red := &fakeRedactor{}
	body := `{"store_id":1659303,"orders_to_redact":[1]}`
	if code := postPrivacy(privacyRouter(red), "customers-redact", body, hex.EncodeToString(sign(body))); code != http.StatusOK {
		t.Fatalf("sin cliente: %d (un 500 haría reintentar 48 horas)", code)
	}
	if len(red.got) != 0 {
		t.Fatal("no había a quién borrar")
	}
}
