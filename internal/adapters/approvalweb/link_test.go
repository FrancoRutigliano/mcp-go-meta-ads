package approvalweb

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var testKey = []byte("clave-de-prueba-de-al-menos-32-bytes!!")

func fixedClock(t time.Time) func() time.Time { return func() time.Time { return t } }

func newTestSigner(t *testing.T, now time.Time) *Signer {
	t.Helper()
	s, err := NewSigner(testKey, time.Hour, fixedClock(now))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSignAndVerifyRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC)
	s := newTestSigner(t, now)

	token, expires := s.Sign(SubjectRecommendation, 42)
	got, err := s.Verify(token)

	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if got.Subject != SubjectRecommendation || got.ID != 42 {
		t.Errorf("link = %+v", got)
	}
	if !expires.Equal(now.Add(time.Hour)) || !got.ExpiresAt.Equal(expires) {
		t.Errorf("vence %v / %v, quería %v", expires, got.ExpiresAt, now.Add(time.Hour))
	}
}

func TestVerifyRejectsExpiredLink(t *testing.T) {
	now := time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC)
	token, _ := newTestSigner(t, now).Sign(SubjectDailyCap, 0)

	_, err := newTestSigner(t, now.Add(time.Hour+time.Second)).Verify(token)

	if !errors.Is(err, ErrLinkExpired) {
		t.Errorf("error = %v, quería ErrLinkExpired", err)
	}
}

func TestVerifyRejectsTamperedOrForeignLinks(t *testing.T) {
	now := time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC)
	s := newTestSigner(t, now)
	token, _ := s.Sign(SubjectRecommendation, 42)
	other, err := NewSigner([]byte("otra-clave-distinta-de-al-menos-32-bytes"), time.Hour, fixedClock(now))
	if err != nil {
		t.Fatal(err)
	}
	foreign, _ := other.Sign(SubjectRecommendation, 42)
	payload, sig, _ := strings.Cut(token, ".")
	forgedPayload := encode([]byte("rec.43." + strings.Split(string(mustDecode(t, payload)), ".")[2]))

	tests := []struct {
		name  string
		token string
	}{
		{"vacío", ""},
		{"sin firma", payload},
		{"firma de otra clave", foreign},
		{"id cambiado", forgedPayload + "." + sig},
		{"basura", "no.es-un-link"},
		{"firma truncada", payload + "." + sig[:10]},
		{"firma con salto de línea", payload + "." + sig[:20] + "\n" + sig[20:]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := s.Verify(tt.token); !errors.Is(err, ErrLinkInvalid) {
				t.Errorf("error = %v, quería ErrLinkInvalid", err)
			}
		})
	}
}

func TestVerifyRejectsMalformedSignedPayloads(t *testing.T) {
	now := time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC)
	s := newTestSigner(t, now)
	payloads := []string{"rec.42", "xxx.42.1797300000", "rec.abc.1797300000", "rec.42.mañana", "rec.-1.1797300000", "cap.5.1797300000"}
	for _, p := range payloads {
		t.Run(p, func(t *testing.T) {
			token := s.signPayload(p)
			if _, err := s.Verify(token); !errors.Is(err, ErrLinkInvalid) {
				t.Errorf("error = %v, quería ErrLinkInvalid", err)
			}
		})
	}
}

func TestNewSignerRejectsShortKeyAndBadTTL(t *testing.T) {
	if _, err := NewSigner([]byte("corta"), time.Hour, time.Now); err == nil {
		t.Error("una clave corta tiene que rechazarse")
	}
	if _, err := NewSigner(testKey, 0, time.Now); err == nil {
		t.Error("una vigencia de cero tiene que rechazarse")
	}
}

func TestDeriveKeyIsStableAndDependsOnSecret(t *testing.T) {
	a, b := DeriveKey("JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"), DeriveKey("JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP")
	c := DeriveKey("KBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP")

	if string(a) != string(b) {
		t.Error("la misma clave tiene que dar la misma llave")
	}
	if string(a) == string(c) || len(a) < minKeyBytes {
		t.Errorf("llave derivada inválida (largo %d)", len(a))
	}
	if strings.Contains(string(a), "JBSWY3DP") {
		t.Error("la llave no puede contener la clave del código")
	}
}

func mustDecode(t *testing.T, s string) []byte {
	t.Helper()
	b, err := decode(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
