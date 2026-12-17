package mailcampaign

import (
	"errors"
	"testing"
)

func TestFingerprint(t *testing.T) {
	if Fingerprint("ab", "c") == Fingerprint("a", "bc") {
		t.Fatal("la huella no separa las partes")
	}
	first, again := Fingerprint("x"), Fingerprint("x")
	if first != again || first == Fingerprint("y") {
		t.Fatal("la huella no es estable o no cambia con el contenido")
	}
}

func TestCheckTest(t *testing.T) {
	cur := Fingerprint("actual")
	old := Fingerprint("vieja")
	tests := []struct {
		name  string
		last  TestMail
		found bool
		seen  string
		want  error
	}{
		{"sin prueba", TestMail{}, false, cur, ErrTestMissing},
		{"prueba de otro contenido", TestMail{Fingerprint: old}, true, old, ErrTestOutdated},
		{"sin check", TestMail{Fingerprint: cur}, true, "", ErrTestNotChecked},
		{"check de una prueba vieja", TestMail{Fingerprint: cur}, true, old, ErrTestOutdated},
		{"prueba y check del contenido actual", TestMail{Fingerprint: cur}, true, cur, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := CheckTest(tt.last, tt.found, cur, tt.seen); !errors.Is(err, tt.want) {
				t.Fatalf("CheckTest = %v, quiero %v", err, tt.want)
			}
		})
	}
}

func TestTestMailFinished(t *testing.T) {
	tm := TestMail{ID: 1, Mails: 4, Status: TestSending}
	done := tm.Finished(TestFailed, 2, "Resend rechazó")
	if tm.Status != TestSending || tm.Mails != 4 {
		t.Fatal("Finished cambió la original")
	}
	if done.Status != TestFailed || done.Mails != 2 || done.Detail != "Resend rechazó" {
		t.Fatalf("terminada %+v", done)
	}
}
