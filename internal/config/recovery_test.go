package config

import (
	"errors"
	"strings"
	"testing"
)

func recoveryEnv(kv map[string]string) func(string) string {
	return func(k string) string { return kv[k] }
}

func TestLoadRecovery(t *testing.T) {
	off, err := loadRecovery(recoveryEnv(nil))
	if err != nil || off.Enabled() || off.DailyCap != 100 || off.PurchaseDailyCap != 30 || off.CampaignDailyCap != 90 {
		t.Fatalf("apagado = %+v, %v", off, err)
	}
	on, err := loadRecovery(recoveryEnv(map[string]string{"RESEND_API_KEY": "re_x", "RECOVERY_FROM_EMAIL": "Más Hats <hola@mashats.com>", "RECOVERY_DAILY_CAP": "40",
		"PURCHASE_MAIL_DAILY_CAP": "12", "CAMPAIGN_MAIL_DAILY_CAP": "70"}))
	if err != nil || !on.Enabled() || on.DailyCap != 40 || on.PurchaseDailyCap != 12 || on.CampaignDailyCap != 70 {
		t.Fatalf("prendido = %+v, %v", on, err)
	}
	if strings.Contains(on.state(), "re_x") {
		t.Fatal("el estado no muestra la clave")
	}
	bad := map[string]map[string]string{
		"sólo la clave":        {"RESEND_API_KEY": "re_x"},
		"from inválido":        {"RESEND_API_KEY": "re_x", "RECOVERY_FROM_EMAIL": "no es mail"},
		"tope cero":            {"RECOVERY_DAILY_CAP": "0"},
		"tope enorme":          {"RECOVERY_DAILY_CAP": "5000"},
		"tope post compra mal": {"PURCHASE_MAIL_DAILY_CAP": "x"},
		"tope campañas mal":    {"CAMPAIGN_MAIL_DAILY_CAP": "0"},
	}
	for name, env := range bad {
		if _, err := loadRecovery(recoveryEnv(env)); err == nil {
			t.Errorf("%s: tendría que fallar", name)
		}
	}
	if _, err := loadRecovery(recoveryEnv(map[string]string{"RECOVERY_FROM_EMAIL": "a@b.com"})); !errors.Is(err, ErrRecoveryIncomplete) {
		t.Fatalf("sólo el from: %v", err)
	}
}

func TestLoadRecovery_WebhookSecret(t *testing.T) {
	base := map[string]string{"RESEND_API_KEY": "re_x", "RECOVERY_FROM_EMAIL": "hola@mashats.com"}
	with := func(secret string) map[string]string {
		m := map[string]string{"RESEND_WEBHOOK_SECRET": secret}
		for k, v := range base {
			m[k] = v
		}
		return m
	}

	off, err := loadRecovery(recoveryEnv(base))
	if err != nil || off.WebhookEnabled() {
		t.Fatalf("sin clave = %+v, %v", off, err)
	}
	on, err := loadRecovery(recoveryEnv(with(" whsec_abc= ")))
	if err != nil || !on.WebhookEnabled() || on.WebhookSecret != "whsec_abc=" {
		t.Fatalf("con clave = %+v, %v", on, err)
	}
	if strings.Contains(on.state(), "whsec_abc") || !strings.Contains(on.state(), "resultados") {
		t.Fatalf("estado = %q", on.state())
	}
	if _, err := loadRecovery(recoveryEnv(with("abc"))); !errors.Is(err, ErrRecoveryWebhookSecret) {
		t.Errorf("sin whsec_: %v", err)
	}
	if _, err := loadRecovery(recoveryEnv(map[string]string{"RESEND_WEBHOOK_SECRET": "whsec_abc"})); !errors.Is(err, ErrRecoveryWebhookSecret) {
		t.Errorf("clave sin Resend: %v", err)
	}
}

func TestLoadRecovery_TestRecipients(t *testing.T) {
	base := func(list string) map[string]string {
		return map[string]string{"RESEND_API_KEY": "re_x", "RECOVERY_FROM_EMAIL": "hola@mashats.com", "TEST_MAIL_RECIPIENTS": list}
	}
	none, err := loadRecovery(recoveryEnv(base("")))
	if err != nil || len(none.TestRecipients) != 0 {
		t.Fatalf("sin mails de prueba = %+v, %v", none.TestRecipients, err)
	}
	got, err := loadRecovery(recoveryEnv(base(" Franco@Example.com, socia@example.com ,franco@example.com")))
	if err != nil || strings.Join(got.TestRecipients, ",") != "franco@example.com,socia@example.com" {
		t.Fatalf("mails de prueba = %v, %v", got.TestRecipients, err)
	}
	if strings.Contains(got.state(), "example.com") || !strings.Contains(got.state(), "2 mails de prueba") {
		t.Fatalf("el estado no muestra las direcciones: %s", got.state())
	}
	for name, list := range map[string]string{
		"no es mail": "franco",
		"con nombre": "Franco <franco@example.com>",
		"demasiados": "a@x.com,b@x.com,c@x.com,d@x.com,e@x.com,f@x.com",
		"sin Resend": "",
	} {
		env := base(list)
		if name == "sin Resend" {
			env = map[string]string{"TEST_MAIL_RECIPIENTS": "franco@example.com"}
		}
		if _, err := loadRecovery(recoveryEnv(env)); !errors.Is(err, ErrTestRecipients) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
