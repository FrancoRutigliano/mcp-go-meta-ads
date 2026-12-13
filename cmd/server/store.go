package main

import (
	"log/slog"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/tiendanube"
	"github.com/mashats/meta-ads-manager/internal/app/storeapp"
	"github.com/mashats/meta-ads-manager/internal/config"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// buildStore conecta Tiendanube en sólo lectura. Sin credenciales, sus
// herramientas no se publican y el freno de stock falla cerrado.
func buildStore(cfg *config.Config) (*storeapp.Service, ports.StockChecker) {
	if !cfg.Tiendanube.Enabled() {
		slog.Warn("Tiendanube sin conectar: sus herramientas no se publican y todo cambio que requiera stock se rechaza")
		return nil, stockUnavailable{}
	}
	client := tiendanube.New(cfg.Tiendanube.AccessToken, cfg.Tiendanube.StoreID,
		tiendanube.WithUserAgent(cfg.Tiendanube.UserAgent))
	svc := storeapp.New(client, cfg.Timezone, time.Now)
	slog.Info("Tiendanube conectado en sólo lectura", "store_id", cfg.Tiendanube.StoreID)
	return svc, svc
}
