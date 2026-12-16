package resend

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailevent"
)

type recorder struct {
	got []mailevent.Event
	err error
}

func (r *recorder) Record(_ context.Context, e mailevent.Event) error {
	if r.err != nil {
		return r.err
	}
	r.got = append(r.got, e)
	return nil
}

func post(t *testing.T, h http.Handler, hdr http.Header, body string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, WebhookPath, strings.NewReader(body))
	for k, v := range hdr {
		req.Header[k] = v
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestWebhookHandler(t *testing.T) {
	v, _ := NewWebhookVerifier(testSecret())
	now := time.Unix(1_800_000_000, 0)
	opened := `{"type":"email.opened","created_at":"2026-12-16T18:00:00Z","data":{"email_id":"re_1","to":["ana@example.com"]}}`

	t.Run("aviso bueno se guarda", func(t *testing.T) {
		rec := &recorder{}
		h := WebhookHandler(v, rec, func() time.Time { return now })
		if code := post(t, h, signed("msg_1", now, opened), opened); code != http.StatusOK {
			t.Fatalf("code = %d", code)
		}
		if len(rec.got) != 1 || rec.got[0].Kind != mailevent.Opened {
			t.Fatalf("guardado = %+v", rec.got)
		}
	})
	t.Run("firma mala no se guarda", func(t *testing.T) {
		rec := &recorder{}
		h := WebhookHandler(v, rec, func() time.Time { return now })
		hdr := signed("msg_1", now, opened)
		if code := post(t, h, hdr, opened+" "); code != http.StatusUnauthorized || len(rec.got) != 0 {
			t.Fatalf("code = %d, guardado = %v", code, rec.got)
		}
	})
	t.Run("aviso que no interesa: 200 sin guardar", func(t *testing.T) {
		rec := &recorder{}
		body := `{"type":"contact.created","created_at":"2026-12-16T18:00:00Z","data":{}}`
		h := WebhookHandler(v, rec, func() time.Time { return now })
		if code := post(t, h, signed("msg_2", now, body), body); code != http.StatusOK || len(rec.got) != 0 {
			t.Fatalf("code = %d", code)
		}
	})
	t.Run("base caída: 500 para que Resend reintente", func(t *testing.T) {
		rec := &recorder{err: errors.New("base caída")}
		h := WebhookHandler(v, rec, func() time.Time { return now })
		if code := post(t, h, signed("msg_1", now, opened), opened); code != http.StatusInternalServerError {
			t.Fatalf("code = %d", code)
		}
	})
	t.Run("aviso inválido: 400", func(t *testing.T) {
		rec := &recorder{err: domain.NewError(domain.KindInvalidInput, "x", mailevent.ErrInvalidEvent)}
		h := WebhookHandler(v, rec, func() time.Time { return now })
		if code := post(t, h, signed("msg_1", now, opened), opened); code != http.StatusBadRequest {
			t.Fatalf("code = %d", code)
		}
	})
	t.Run("cuerpo enorme: 413", func(t *testing.T) {
		big := strings.Repeat("x", maxWebhookBody+1)
		h := WebhookHandler(v, &recorder{}, func() time.Time { return now })
		if code := post(t, h, signed("msg_1", now, big), big); code != http.StatusRequestEntityTooLarge {
			t.Fatalf("code = %d", code)
		}
	})
	t.Run("sin cabeceras: 401 sin leer el cuerpo", func(t *testing.T) {
		rec := &recorder{}
		h := WebhookHandler(v, rec, func() time.Time { return now })
		if code := post(t, h, http.Header{}, opened); code != http.StatusUnauthorized || len(rec.got) != 0 {
			t.Fatalf("code = %d", code)
		}
	})
	t.Run("GET no", func(t *testing.T) {
		h := WebhookHandler(v, &recorder{}, func() time.Time { return now })
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, WebhookPath, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("code = %d", rec.Code)
		}
	})
}
