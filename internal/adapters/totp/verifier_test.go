package totp

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/pquerna/otp"
	pqtotp "github.com/pquerna/otp/totp"

	"github.com/mashats/meta-ads-manager/internal/adapters/memregistry"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
)

// testSecret es una clave de 160 bits que sólo existe en los tests.
const testSecret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"

var t0 = time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)

func codeAt(t *testing.T, at time.Time) string {
	t.Helper()
	c, err := pqtotp.GenerateCodeCustom(testSecret, at, pqtotp.ValidateOpts{Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func newVerifier(t *testing.T) (*Verifier, *clock) {
	t.Helper()
	c := &clock{now: t0}
	v, err := New(testSecret, memregistry.New(), c.Now)
	if err != nil {
		t.Fatal(err)
	}
	return v, c
}

func req(code string) registryapp.ApprovalRequest {
	return registryapp.ApprovalRequest{Action: registryapp.ActionApproveRecommendation, SubjectID: 7, ApprovedBy: "duet", Proof: code}
}

func TestValidCodeReturnsVerifiedIdentity(t *testing.T) {
	v, _ := newVerifier(t)

	identity, err := v.Verify(context.Background(), req(codeAt(t, t0)))

	if err != nil || identity != Identity {
		t.Fatalf("identidad %q, error %v", identity, err)
	}
}

func TestCodeFromPreviousWindowIsAccepted(t *testing.T) {
	v, _ := newVerifier(t)

	if _, err := v.Verify(context.Background(), req(codeAt(t, t0.Add(-30*time.Second)))); err != nil {
		t.Fatalf("un código de hace 30 segundos tiene que servir: %v", err)
	}
}

func TestCodeCannotBeReused(t *testing.T) {
	v, _ := newVerifier(t)
	code := codeAt(t, t0)
	if _, err := v.Verify(context.Background(), req(code)); err != nil {
		t.Fatal(err)
	}

	_, err := v.Verify(context.Background(), req(code))

	if !errors.Is(err, registryapp.ErrApprovalUnverified) {
		t.Fatalf("el mismo código dos veces: %v", err)
	}
	// Uno anterior al ya usado tampoco sirve.
	if _, err := v.Verify(context.Background(), req(codeAt(t, t0.Add(-30*time.Second)))); !errors.Is(err, registryapp.ErrApprovalUnverified) {
		t.Fatalf("código anterior al usado: %v", err)
	}
}

func TestRejectedCodes(t *testing.T) {
	tests := []struct {
		name string
		code func(t *testing.T) string
	}{
		{"vacío", func(*testing.T) string { return "" }},
		{"no numérico", func(*testing.T) string { return "12a456" }},
		{"cinco dígitos", func(*testing.T) string { return "12345" }},
		{"de hace dos minutos", func(t *testing.T) string { return codeAt(t, t0.Add(-2*time.Minute)) }},
		{"del futuro", func(t *testing.T) string { return codeAt(t, t0.Add(2*time.Minute)) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, _ := newVerifier(t)
			if id, err := v.Verify(context.Background(), req(tt.code(t))); !errors.Is(err, registryapp.ErrApprovalUnverified) || id != "" {
				t.Fatalf("identidad %q, error %v", id, err)
			}
		})
	}
}

func TestTooManyWrongCodesLocksOut(t *testing.T) {
	v, c := newVerifier(t)
	for range MaxFailures {
		_, _ = v.Verify(context.Background(), req("000000"))
	}

	_, err := v.Verify(context.Background(), req(codeAt(t, t0)))
	if !errors.Is(err, registryapp.ErrApprovalUnverified) {
		t.Fatalf("bloqueado tras %d errores, un código bueno igual se rechaza: %v", MaxFailures, err)
	}

	c.now = t0.Add(FailureWindow + time.Second)
	if _, err := v.Verify(context.Background(), req(codeAt(t, c.now))); err != nil {
		t.Fatalf("pasada la ventana vuelve a funcionar: %v", err)
	}
}

// brokenSteps falla al registrar el código usado; los fallos andan bien.
type brokenSteps struct{ *memregistry.Store }

func (brokenSteps) ConsumeApprovalStep(context.Context, int64) (bool, error) {
	return false, errors.New("base caída")
}

// brokenFailures no puede contar ni guardar los códigos incorrectos.
type brokenFailures struct{ *memregistry.Store }

func (brokenFailures) CountApprovalFailures(context.Context, time.Time) (int, error) {
	return 0, errors.New("base caída")
}

func (brokenFailures) RecordApprovalFailure(context.Context, time.Time) error {
	return errors.New("base caída")
}

func TestLockoutSurvivesRestart(t *testing.T) {
	// El agente tiene el link: si un despliegue borrara los fallos, podría
	// seguir probando códigos al azar.
	store := memregistry.New()
	c := &clock{now: t0}
	first, _ := New(testSecret, store, c.Now)
	for range MaxFailures {
		_, _ = first.Verify(context.Background(), req("000000"))
	}

	restarted, _ := New(testSecret, store, c.Now)
	_, err := restarted.Verify(context.Background(), req(codeAt(t, t0)))

	if !errors.Is(err, registryapp.ErrApprovalUnverified) {
		t.Fatalf("tras reiniciar sigue bloqueado: %v", err)
	}
}

func TestDailyLimitOfWrongCodes(t *testing.T) {
	v, c := newVerifier(t)
	// Un fallo cada 20 minutos nunca llena la ventana de 15, pero sí el día.
	for i := range MaxDailyFailures {
		c.now = t0.Add(time.Duration(i) * 20 * time.Minute)
		_, _ = v.Verify(context.Background(), req("000000"))
	}
	c.now = c.now.Add(20 * time.Minute)

	if _, err := v.Verify(context.Background(), req(codeAt(t, c.now))); !errors.Is(err, registryapp.ErrApprovalUnverified) {
		t.Fatalf("tras %d errores en el día, se bloquea: %v", MaxDailyFailures, err)
	}

	c.now = t0.Add(DailyFailureWindow + 10*time.Hour)
	if _, err := v.Verify(context.Background(), req(codeAt(t, c.now))); err != nil {
		t.Fatalf("pasado el día vuelve a funcionar: %v", err)
	}
}

func TestFailureStoreErrorFailsClosed(t *testing.T) {
	v, err := New(testSecret, brokenFailures{memregistry.New()}, func() time.Time { return t0 })
	if err != nil {
		t.Fatal(err)
	}

	if id, err := v.Verify(context.Background(), req(codeAt(t, t0))); err == nil || id != "" {
		t.Fatalf("sin poder contar los fallos no se aprueba: %q %v", id, err)
	}
}

func TestStepStoreFailureFailsClosed(t *testing.T) {
	v, err := New(testSecret, brokenSteps{memregistry.New()}, func() time.Time { return t0 })
	if err != nil {
		t.Fatal(err)
	}

	if id, err := v.Verify(context.Background(), req(codeAt(t, t0))); err == nil || id != "" {
		t.Fatalf("sin poder registrar el código no se aprueba: %q %v", id, err)
	}
}

func TestNewRejectsWeakOrInvalidSecret(t *testing.T) {
	for _, s := range []string{"", "no-es-base32!", "JBSWY3DP"} {
		if _, err := New(s, memregistry.New(), time.Now); !errors.Is(err, ErrInvalidSecret) {
			t.Errorf("clave %q: %v", s, err)
		}
	}
	if _, err := New(testSecret, nil, time.Now); err == nil {
		t.Error("sin almacén de códigos usados no se construye")
	}
	if _, err := New("jbsw y3dp ehpk 3pxp jbsw y3dp ehpk 3pxp", memregistry.New(), time.Now); err != nil {
		t.Errorf("acepta la clave con espacios y minúsculas, como la muestran las apps: %v", err)
	}
}

func TestParallelGuessesCannotExceedLockout(t *testing.T) {
	v, _ := newVerifier(t)
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = v.Verify(context.Background(), req("000000")) }()
	}
	wg.Wait()
	v.mu.Lock()
	n := len(v.failures)
	v.mu.Unlock()
	if n != MaxFailures {
		t.Fatalf("se probaron %d códigos, el máximo es %d", n, MaxFailures)
	}
}
