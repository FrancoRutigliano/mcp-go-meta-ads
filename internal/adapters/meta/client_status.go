package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

const adFields = "id,name,status,effective_status,adset_id,campaign_id"

type rawAd struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Status          string `json:"status"`
	EffectiveStatus string `json:"effective_status"`
	AdSetID         string `json:"adset_id"`
	CampaignID      string `json:"campaign_id"`
}

// GetAd implementa ports.MetaReader. Devuelve un anuncio puntual.
func (c *Client) GetAd(ctx context.Context, id string) (domain.Ad, error) {
	const op = "meta.GetAd"
	if !domain.ValidMetaID(id) {
		return domain.Ad{}, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("id de anuncio inválido: %q", id))
	}
	params := url.Values{}
	params.Set("fields", adFields)

	body, err := c.get(ctx, id, params, op)
	if err != nil {
		return domain.Ad{}, err
	}
	var ra rawAd
	if err := json.Unmarshal(body, &ra); err != nil {
		return domain.Ad{}, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
	}
	return ra.toDomain(), nil
}

func (ra rawAd) toDomain() domain.Ad {
	return domain.Ad{
		ID: ra.ID, Name: ra.Name, Status: domain.AdStatus(ra.Status), EffectiveStatus: ra.EffectiveStatus,
		AdSetID: ra.AdSetID, CampaignID: ra.CampaignID,
	}
}

// UpdateAdSetStatus implementa ports.MetaWriter: pausa o activa un conjunto.
func (c *Client) UpdateAdSetStatus(ctx context.Context, adSetID string, status domain.AdSetStatus) error {
	return c.postStatus(ctx, adSetID, status, "meta.UpdateAdSetStatus")
}

// UpdateAdStatus implementa ports.MetaWriter: pausa o activa un anuncio.
func (c *Client) UpdateAdStatus(ctx context.Context, adID string, status domain.AdStatus) error {
	return c.postStatus(ctx, adID, status, "meta.UpdateAdStatus")
}

// postStatus sólo pausa o activa. Archivar o borrar no se hace desde acá: no
// tiene vuelta atrás y nadie lo aprobó.
func (c *Client) postStatus(ctx context.Context, id string, status domain.CampaignStatus, op string) error {
	if !domain.ValidMetaID(id) {
		return domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("id inválido: %q", id))
	}
	if status != domain.CampaignActive && status != domain.CampaignPaused {
		return domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("sólo se puede pausar o activar, no %q", status))
	}
	params := url.Values{}
	params.Set("status", string(status))
	_, err := c.post(ctx, id, params, op)
	return err
}
