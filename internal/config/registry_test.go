package config

import (
	"errors"
	"strings"
	"testing"
)

func baseRegistryEnv(extra map[string]string) func(string) string {
	m := map[string]string{"META_TOKEN": "tok-123456789", "META_AD_ACCOUNT_ID": "act_1"}
	for k, v := range extra {
		m[k] = v
	}
	return envMap(m)
}

func TestRegistryDefaults(t *testing.T) {
	cfg, err := Load(baseRegistryEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DatabaseURL != "" {
		t.Error("sin DATABASE_URL el registro queda apagado")
	}
	if cfg.Timezone.String() != "America/Argentina/Buenos_Aires" {
		t.Errorf("zona horaria por defecto = %s", cfg.Timezone)
	}
}

func TestRegistryFromEnv(t *testing.T) {
	cfg, err := Load(baseRegistryEnv(map[string]string{
		"DATABASE_URL":     "postgres://u:secreto-largo@host/db",
		"ACCOUNT_TIMEZONE": "UTC",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DatabaseURL == "" || cfg.Timezone.String() != "UTC" {
		t.Errorf("config: %+v", cfg)
	}
	if strings.Contains(cfg.String(), "secreto-largo") {
		t.Error("la URL de la base tiene la contraseña: no puede aparecer en el log")
	}
}

func TestRegistryInvalidTimezone(t *testing.T) {
	_, err := Load(baseRegistryEnv(map[string]string{"ACCOUNT_TIMEZONE": "Marte/Olympus"}))

	if !errors.Is(err, ErrInvalidTimezone) {
		t.Fatalf("error = %v", err)
	}
}

func TestApprovalSecretLoadedAndRedacted(t *testing.T) {
	env := map[string]string{"META_TOKEN": "tok", "META_AD_ACCOUNT_ID": "act_1", "APPROVAL_TOTP_SECRET": " JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP "}
	cfg, err := Load(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ApprovalTOTPSecret != "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP" {
		t.Errorf("clave = %q", cfg.ApprovalTOTPSecret)
	}
	if out := cfg.String(); strings.Contains(out, "JBSWY3DP") || !strings.Contains(out, "Approvals:codigo_6_digitos") {
		t.Errorf("String() = %s", out)
	}
	delete(env, "APPROVAL_TOTP_SECRET")
	cfg, _ = Load(func(k string) string { return env[k] })
	if !strings.Contains(cfg.String(), "Approvals:rechazar_todo") {
		t.Errorf("sin clave: %s", cfg.String())
	}
}
