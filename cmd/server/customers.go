package main

import (
	"log/slog"
	"time"

	mcpadapter "github.com/mashats/meta-ads-manager/internal/adapters/mcp"
	"github.com/mashats/meta-ads-manager/internal/adapters/postgres"
	"github.com/mashats/meta-ads-manager/internal/adapters/tiendanube"
	"github.com/mashats/meta-ads-manager/internal/app/customerapp"
	"github.com/mashats/meta-ads-manager/internal/config"
)

// buildCustomers arma la copia diaria de clientes (DECISIONES.md #61). Hace
// falta la clave secreta de la app: sin poder comprobar los pedidos de borrado
// de Tiendanube no se guardan datos de clientes (#31).
func buildCustomers(cfg *config.Config, store *postgres.Store) *customerapp.Service {
	switch {
	case !cfg.Tiendanube.Enabled():
		return nil
	case !cfg.Tiendanube.CustomersEnabled():
		slog.Info("copia de clientes apagada: falta TIENDANUBE_CLIENT_SECRET para comprobar los pedidos de borrado")
		return nil
	}
	shop := tiendanube.New(cfg.Tiendanube.AccessToken, cfg.Tiendanube.StoreID, tiendanube.WithUserAgent(cfg.Tiendanube.UserAgent))
	slog.Info("copia de clientes lista (una vez por día, desde las 4 de la mañana)")
	return customerapp.New(shop, store, time.Now)
}

// storePrivacy hace que los webhooks de privacidad borren de verdad cuando
// hay copia de clientes; sin copia no hay nada que borrar (nil).
func storePrivacy(cfg *config.Config, customers *customerapp.Service) *mcpadapter.StorePrivacy {
	if customers == nil {
		return nil
	}
	return &mcpadapter.StorePrivacy{Secret: cfg.Tiendanube.ClientSecret, StoreID: cfg.Tiendanube.StoreID, Redactor: customers}
}
