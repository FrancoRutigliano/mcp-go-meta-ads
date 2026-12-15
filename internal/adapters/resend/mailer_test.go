package resend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

func testMailer(t *testing.T, h http.HandlerFunc) *Mailer {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	m, err := newWithBaseURL("re_test", "Más Hats <hola@mashats.com>", srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

var mail = ports.OutgoingMail{To: "ana@example.com", Subject: "Tu carrito", Text: "Hola Ana", HTML: "<p>Hola Ana</p>",
	UnsubscribeURL: "https://mcp.example/baja?t=x", IdempotencyKey: "recovery-email-7"}

func TestSend_HTMLAndTextWithOneClickUnsubscribeAndIdempotencyKey(t *testing.T) {
	var got struct {
		From, Subject, Text, HTML string
		To                        []string
		Headers                   map[string]string
	}
	m := testMailer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/emails" || r.Header.Get("Authorization") != "Bearer re_test" || r.Header.Get("Idempotency-Key") != "recovery-email-7" {
			t.Errorf("pedido = %s %v", r.URL, r.Header)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"re_123"}`)
	})

	id, err := m.Send(context.Background(), mail)

	if err != nil || id != "re_123" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if got.From != "Más Hats <hola@mashats.com>" || got.To[0] != "ana@example.com" || got.Text != "Hola Ana" || got.HTML != "<p>Hola Ana</p>" ||
		got.Headers["List-Unsubscribe"] != "<https://mcp.example/baja?t=x>" || got.Headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" {
		t.Fatalf("mail = %+v", got)
	}
}

func TestSend_ClassifiesRejectionsAndDoubts(t *testing.T) {
	cases := map[int]bool{422: true, 403: true, 429: true, 409: false, 500: false}
	for status, rejected := range cases {
		m := testMailer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			fmt.Fprint(w, `{"name":"x","message":"no"}`)
		})
		_, err := m.Send(context.Background(), mail)
		if err == nil || errors.Is(err, recovery.ErrMailRejected) != rejected {
			t.Errorf("%d: err = %v, rechazo seguro esperado = %v", status, err, rejected)
		}
	}
}
