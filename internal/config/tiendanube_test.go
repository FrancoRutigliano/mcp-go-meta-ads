package config

import (
	"errors"
	"strings"
	"testing"
)

func TestTiendanubeConfig(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		wantErr error
		enabled bool
	}{
		{"apagado", nil, nil, false},
		{"completo", map[string]string{"TIENDANUBE_ACCESS_TOKEN": "tn-token-largo", "TIENDANUBE_STORE_ID": "1659303"}, nil, true},
		{"falta store", map[string]string{"TIENDANUBE_ACCESS_TOKEN": "tn-token-largo"}, ErrTiendanubeIncomplete, false},
		{"falta token", map[string]string{"TIENDANUBE_STORE_ID": "1659303"}, ErrTiendanubeIncomplete, false},
		{"store no numérico", map[string]string{"TIENDANUBE_ACCESS_TOKEN": "x", "TIENDANUBE_STORE_ID": "mi-tienda"}, ErrTiendanubeIncomplete, false},
		{"clave sola", map[string]string{"TIENDANUBE_CLIENT_SECRET": "s"}, ErrTiendanubeSecretAlone, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := Load(baseRegistryEnv(c.env))
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("err = %v, want %v", err, c.wantErr)
			}
			if err == nil && cfg.Tiendanube.Enabled() != c.enabled {
				t.Fatalf("enabled = %v", cfg.Tiendanube.Enabled())
			}
		})
	}
}

func TestTiendanubeUserAgentAndRedaction(t *testing.T) {
	cfg, err := Load(baseRegistryEnv(map[string]string{
		"TIENDANUBE_ACCESS_TOKEN": "tn-token-secreto-largo", "TIENDANUBE_STORE_ID": "1659303",
		"TIENDANUBE_USER_AGENT": "Mi App (contacto@x.com)",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tiendanube.UserAgent != "Mi App (contacto@x.com)" {
		t.Fatalf("UA = %q", cfg.Tiendanube.UserAgent)
	}
	s := cfg.String()
	if strings.Contains(s, "tn-token-secreto-largo") || !strings.Contains(s, "Tiendanube:1659303") {
		t.Fatalf("String = %s", s)
	}
	cfg2, _ := Load(baseRegistryEnv(nil))
	if !strings.Contains(cfg2.String(), "Tiendanube:apagado") {
		t.Fatalf("String = %s", cfg2.String())
	}
}

func TestTiendanubeClientSecretEnablesCustomers(t *testing.T) {
	base := map[string]string{"TIENDANUBE_ACCESS_TOKEN": "tn-token-largo", "TIENDANUBE_STORE_ID": "1659303"}
	cfg, err := Load(baseRegistryEnv(base))
	if err != nil || cfg.Tiendanube.CustomersEnabled() {
		t.Fatalf("sin clave: %v %v", cfg.Tiendanube.CustomersEnabled(), err)
	}
	base["TIENDANUBE_CLIENT_SECRET"] = " clave-secreta-app "
	cfg, err = Load(baseRegistryEnv(base))
	if err != nil || !cfg.Tiendanube.CustomersEnabled() || cfg.Tiendanube.ClientSecret != "clave-secreta-app" {
		t.Fatalf("con clave: %v %v", cfg.Tiendanube.CustomersEnabled(), err)
	}
	s := cfg.String()
	if strings.Contains(s, "clave-secreta-app") || !strings.Contains(s, "Tiendanube:1659303+clientes") {
		t.Fatalf("String = %s", s)
	}
}
