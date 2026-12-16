package resend

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/mailevent"
)

var testKey = []byte("clave-de-prueba-de-32-bytes-xxxx")

func testSecret() string { return "whsec_" + base64.StdEncoding.EncodeToString(testKey) }

func signed(id string, at time.Time, body string) http.Header {
	ts := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, testKey)
	mac.Write([]byte(id + "." + ts + "." + body))
	h := http.Header{}
	h.Set("svix-id", id)
	h.Set("svix-timestamp", ts)
	h.Set("svix-signature", "v1,firmavieja v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	return h
}

func TestNewWebhookVerifier_RejectsBadSecret(t *testing.T) {
	for _, s := range []string{"", "abc", "whsec_", "whsec_no-es-base64!!"} {
		if _, err := NewWebhookVerifier(s); err == nil {
			t.Errorf("%q tendría que fallar", s)
		}
	}
}

func TestVerify(t *testing.T) {
	v, err := NewWebhookVerifier(testSecret())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	body := `{"type":"email.opened"}`

	if err := v.Verify(signed("msg_1", now, body), []byte(body), now); err != nil {
		t.Fatalf("firma buena: %v", err)
	}

	tampered := signed("msg_1", now, body)
	if err := v.Verify(tampered, []byte(body+" "), now); !errors.Is(err, ErrBadSignature) {
		t.Errorf("cuerpo cambiado: %v", err)
	}
	if err := v.Verify(signed("msg_1", now.Add(-6*time.Minute), body), []byte(body), now); !errors.Is(err, ErrBadSignature) {
		t.Errorf("aviso viejo: %v", err)
	}
	if err := v.Verify(signed("msg_1", now.Add(6*time.Minute), body), []byte(body), now); !errors.Is(err, ErrBadSignature) {
		t.Errorf("aviso del futuro: %v", err)
	}
	other := signed("msg_2", now, body)
	other.Set("svix-id", "msg_1")
	if err := v.Verify(other, []byte(body), now); !errors.Is(err, ErrBadSignature) {
		t.Errorf("id cambiado: %v", err)
	}
	if err := v.Verify(http.Header{}, []byte(body), now); !errors.Is(err, ErrBadSignature) {
		t.Errorf("sin cabeceras: %v", err)
	}
}

func TestParseEvent(t *testing.T) {
	h := http.Header{}
	h.Set("svix-id", "msg_abc")

	clicked := `{"type":"email.clicked","created_at":"2026-12-16T18:00:00.000Z","data":{"email_id":"4ef9a417","to":["ana@example.com"],
	 "click":{"link":"https://mashats.com.ar/checkout","timestamp":"2026-12-16T18:00:01.000Z"}}}`
	got, err := ParseEvent(h, []byte(clicked))
	if err != nil {
		t.Fatal(err)
	}
	want := mailevent.Event{ID: "msg_abc", EmailID: "4ef9a417", Kind: mailevent.Clicked,
		At: time.Date(2026, 12, 16, 18, 0, 0, 0, time.UTC), Link: "https://mashats.com.ar/checkout"}
	if got != want {
		t.Errorf("clic = %+v", got)
	}

	bounced := `{"type":"email.bounced","created_at":"2026-12-16T18:00:00Z","data":{"email_id":"e2","to":["x@example.com"],
	 "bounce":{"type":"Permanent","subType":"General","message":"no existe"}}}`
	got, err = ParseEvent(h, []byte(bounced))
	if err != nil || got.BounceType != "Permanent" || got.Detail != "no existe" || !got.StopsMailing() {
		t.Errorf("rebote = %+v, %v", got, err)
	}

	if _, err := ParseEvent(h, []byte(`{"type":"contact.created","created_at":"2026-12-16T18:00:00Z","data":{}}`)); !errors.Is(err, ErrIgnoredEvent) {
		t.Errorf("contacto: %v", err)
	}
	if _, err := ParseEvent(h, []byte(`{"type":"email.opened","data":{"email_id":"e3"}}`)); !errors.Is(err, mailevent.ErrInvalidEvent) {
		t.Errorf("sin fecha: %v", err)
	}
	if _, err := ParseEvent(h, []byte(`no es json`)); !errors.Is(err, mailevent.ErrInvalidEvent) {
		t.Errorf("basura: %v", err)
	}
}
