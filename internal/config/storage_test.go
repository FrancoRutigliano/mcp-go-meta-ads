package config

import (
	"errors"
	"strings"
	"testing"
)

func storageEnv(over map[string]string) func(string) string {
	env := map[string]string{"S3_ENDPOINT": "https://t3.storageapi.dev", "S3_BUCKET": "creatives-x", "S3_REGION": "iad",
		"S3_ACCESS_KEY": "ak", "S3_SECRET_KEY": "sk"}
	for k, v := range over {
		env[k] = v
	}
	return func(k string) string { return env[k] }
}

func TestLoadStorage(t *testing.T) {
	s, err := loadStorage(storageEnv(nil))
	if err != nil || !s.Enabled() || s.state() != "creatives-x en iad" || strings.Contains(s.state(), "sk") {
		t.Fatalf("completo = %+v, %v", s, err)
	}
	none := map[string]string{"S3_ENDPOINT": "", "S3_BUCKET": "", "S3_REGION": "", "S3_ACCESS_KEY": "", "S3_SECRET_KEY": ""}
	if s, err := loadStorage(storageEnv(none)); err != nil || s.Enabled() {
		t.Fatalf("vacío = %+v, %v", s, err)
	}
	if _, err := loadStorage(storageEnv(map[string]string{"S3_SECRET_KEY": ""})); !errors.Is(err, ErrStorageIncomplete) {
		t.Fatalf("incompleto: %v", err)
	}
	if _, err := loadStorage(storageEnv(map[string]string{"S3_ENDPOINT": "http://x"})); !errors.Is(err, ErrStorageEndpoint) {
		t.Fatalf("http: %v", err)
	}
}
