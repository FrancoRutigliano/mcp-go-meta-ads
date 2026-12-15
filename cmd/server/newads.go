package main

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/httpimage"
	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/app/storeapp"
	"github.com/mashats/meta-ads-manager/internal/config"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// imageTimeout acota bajar la foto de un producto.
const imageTimeout = 30 * time.Second

// buildNewAds habilita propose_new_ad (DECISIONES.md #49). Necesita la página
// de la tienda y Tiendanube (el stock); el bucket es opcional: sin él sólo se
// usa la foto del producto.
func buildNewAds(cfg *config.Config, reader ports.MetaReader, proposals app.ProposalStore, confirm *app.ConfirmProposal,
	storeSvc *storeapp.Service, reg registryParts) *app.ProposeNewAd {
	if !cfg.Identity.Enabled() || storeSvc == nil {
		slog.Warn("propose_new_ad apagado: falta META_PAGE_ID o Tiendanube")
		return nil
	}
	setup := app.NewAdSetup{
		PageID: cfg.Identity.PageID, InstagramUserID: cfg.Identity.InstagramUserID, Products: storeSvc,
		Objects: reg.objects, Images: httpimage.New(&http.Client{Timeout: imageTimeout}),
	}
	if reg.linker != nil {
		setup.Linker = reg.linker
	}
	confirm.WithNewAds(setup)
	var objects app.ObjectStat
	if reg.objects != nil {
		objects = reg.objects
	}
	slog.Info("propose_new_ad listo", "bucket", reg.objects != nil, "instagram", cfg.Identity.InstagramUserID != "")
	return app.NewProposeNewAd(reader, proposals, storeSvc, objects)
}
