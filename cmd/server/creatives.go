package main

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/postgres"
	"github.com/mashats/meta-ads-manager/internal/adapters/s3store"
	"github.com/mashats/meta-ads-manager/internal/app/creativeapp"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/config"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// bucketTimeout acota subir o bajar un archivo; los videos son cortos.
const bucketTimeout = 5 * time.Minute

// buildCreatives arma el bucket privado de los creativos (DECISIONES.md #48).
// Sin las variables S3_* sus herramientas no se publican.
func buildCreatives(cfg *config.Config, store *postgres.Store, verifier registryapp.ApprovalVerifier,
	ads creativeapp.AdReader) (*creativeapp.Service, ports.ObjectStore) {
	if !cfg.Storage.Enabled() {
		slog.Warn("bucket de creativos apagado: faltan las variables S3_*")
		return nil, nil
	}
	objects := s3store.New(s3store.Config{
		Endpoint: cfg.Storage.Endpoint, Bucket: cfg.Storage.Bucket, Region: cfg.Storage.Region,
		AccessKey: cfg.Storage.AccessKey, SecretKey: cfg.Storage.SecretKey,
	}, &http.Client{Timeout: bucketTimeout})
	svc := creativeapp.New(creativeapp.Deps{Objects: objects, Store: store, Ads: ads, Verifier: verifier}, time.Now)
	slog.Info("bucket de creativos listo", "bucket", cfg.Storage.Bucket, "region", cfg.Storage.Region)
	return svc, objects
}
