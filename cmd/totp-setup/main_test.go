package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	pqtotp "github.com/pquerna/otp/totp"
)

func TestRunAcceptsValidCodeAfterWrongOne(t *testing.T) {
	key, err := pqtotp.Generate(pqtotp.GenerateOpts{Issuer: issuer, AccountName: accountName})
	if err != nil {
		t.Fatal(err)
	}
	code, _ := pqtotp.GenerateCode(key.Secret(), time.Now())
	var out bytes.Buffer

	err = run(strings.NewReader("000000\n"+code+"\n"), &out, key)

	if err != nil || !strings.Contains(out.String(), "Listo") || !strings.Contains(out.String(), key.Secret()) {
		t.Fatalf("error %v, salida:\n%s", err, out.String())
	}
}

func TestRunGivesUpAfterMaxTries(t *testing.T) {
	key, _ := pqtotp.Generate(pqtotp.GenerateOpts{Issuer: issuer, AccountName: accountName})

	if err := run(strings.NewReader(strings.Repeat("000000\n", maxTries)), &bytes.Buffer{}, key); err == nil {
		t.Fatal("tres códigos malos tienen que fallar")
	}
	if err := run(strings.NewReader(""), &bytes.Buffer{}, key); err == nil {
		t.Fatal("sin entrada tiene que fallar")
	}
}
