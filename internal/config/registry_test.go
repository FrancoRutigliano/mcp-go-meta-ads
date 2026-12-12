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
