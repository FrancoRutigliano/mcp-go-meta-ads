package config

import (
	"errors"
	"fmt"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// ErrInvalidIdentity: META_PAGE_ID o META_INSTAGRAM_USER_ID no son ids de Meta.
var ErrInvalidIdentity = errors.New("config: META_PAGE_ID y META_INSTAGRAM_USER_ID tienen que ser ids numéricos de Meta")

// IdentityConfig es la página de Facebook y la cuenta de Instagram con las
// que se publican los anuncios nuevos. No son secretos. Sin la página,
// propose_new_ad no se publica.
type IdentityConfig struct {
	PageID          string
	InstagramUserID string // opcional: sin ella el anuncio sale sólo con la página
}

// Enabled indica si se pueden crear anuncios.
func (c IdentityConfig) Enabled() bool { return c.PageID != "" }

func (c IdentityConfig) state() string {
	if !c.Enabled() {
		return "off"
	}
	if c.InstagramUserID == "" {
		return "página " + c.PageID
	}
	return "página " + c.PageID + " e instagram " + c.InstagramUserID
}

func loadIdentity(getenv func(string) string) (IdentityConfig, error) {
	c := IdentityConfig{
		PageID:          strings.TrimSpace(getenv("META_PAGE_ID")),
		InstagramUserID: strings.TrimSpace(getenv("META_INSTAGRAM_USER_ID")),
	}
	for _, id := range []string{c.PageID, c.InstagramUserID} {
		if id != "" && !domain.ValidMetaID(id) {
			return IdentityConfig{}, fmt.Errorf("%w (%q)", ErrInvalidIdentity, id)
		}
	}
	if c.PageID == "" && c.InstagramUserID != "" {
		return IdentityConfig{}, fmt.Errorf("%w: falta META_PAGE_ID", ErrInvalidIdentity)
	}
	return c, nil
}
