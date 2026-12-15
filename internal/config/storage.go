package config

import (
	"errors"
	"net/url"
	"strings"
)

// ErrStorageIncomplete: faltan variables del bucket.
var ErrStorageIncomplete = errors.New("config: S3_ENDPOINT, S3_BUCKET, S3_REGION, S3_ACCESS_KEY y S3_SECRET_KEY van juntas")

// ErrStorageEndpoint: S3_ENDPOINT no es una URL https.
var ErrStorageEndpoint = errors.New("config: S3_ENDPOINT tiene que ser una URL https")

// StorageConfig es el bucket privado de los creativos (DECISIONES.md #48).
type StorageConfig struct {
	Endpoint  string
	Bucket    string
	Region    string
	AccessKey string // secreto — nunca se loguea
	SecretKey string // secreto — nunca se loguea
}

// Enabled indica si hay bucket.
func (s StorageConfig) Enabled() bool { return s.Endpoint != "" }

func loadStorage(getenv func(string) string) (StorageConfig, error) {
	s := StorageConfig{
		Endpoint:  strings.TrimSpace(getenv("S3_ENDPOINT")),
		Bucket:    strings.TrimSpace(getenv("S3_BUCKET")),
		Region:    strings.TrimSpace(getenv("S3_REGION")),
		AccessKey: strings.TrimSpace(getenv("S3_ACCESS_KEY")),
		SecretKey: strings.TrimSpace(getenv("S3_SECRET_KEY")),
	}
	set := 0
	for _, v := range []string{s.Endpoint, s.Bucket, s.Region, s.AccessKey, s.SecretKey} {
		if v != "" {
			set++
		}
	}
	switch set {
	case 0:
		return s, nil
	case 5:
	default:
		return StorageConfig{}, ErrStorageIncomplete
	}
	if u, err := url.Parse(s.Endpoint); err != nil || u.Scheme != "https" || u.Host == "" {
		return StorageConfig{}, ErrStorageEndpoint
	}
	return s, nil
}

func (s StorageConfig) state() string {
	if !s.Enabled() {
		return "apagado"
	}
	return s.Bucket + " en " + s.Region
}
