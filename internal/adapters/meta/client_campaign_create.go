package meta

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// CreateCampaign crea una campaña de ventas pausada, sin presupuesto propio:
// el presupuesto va en su conjunto (DECISIONES.md #43).
func (c *Client) CreateCampaign(ctx context.Context, name string) (string, error) {
	const op = "meta.CreateCampaign"
	name = strings.TrimSpace(name)
	if name == "" {
		return "", domain.NewError(domain.KindInvalidInput, op, errors.New("falta el nombre de la campaña"))
	}
	params := url.Values{
		"name": {name}, "objective": {"OUTCOME_SALES"}, "status": {"PAUSED"},
		"special_ad_categories": {"[]"}, "is_adset_budget_sharing_enabled": {"false"},
	}
	return c.postCreate(ctx, c.accountID+"/campaigns", params, op)
}

// CreateAdSet crea el conjunto de una campaña nueva: pausado, con presupuesto
// diario, optimizado para compras del píxel y ubicaciones automáticas.
func (c *Client) CreateAdSet(ctx context.Context, in domain.NewAdSet) (string, error) {
	const op = "meta.CreateAdSet"
	params, err := adSetParams(in)
	if err != nil {
		return "", domain.NewError(domain.KindInvalidInput, op, err)
	}
	return c.postCreate(ctx, c.accountID+"/adsets", params, op)
}

func adSetParams(in domain.NewAdSet) (url.Values, error) {
	switch {
	case !domain.ValidMetaID(in.CampaignID):
		return nil, fmt.Errorf("id de campaña inválido: %q", in.CampaignID)
	case !domain.ValidMetaID(in.PixelID):
		return nil, fmt.Errorf("id de píxel inválido: %q", in.PixelID)
	case strings.TrimSpace(in.Name) == "":
		return nil, errors.New("falta el nombre del conjunto")
	case in.DailyBudget.Cents <= 0:
		return nil, errors.New("el presupuesto diario tiene que ser mayor a cero")
	case !in.Targeting.HasLocation():
		return nil, errors.New("la segmentación no tiene ubicación")
	}
	targeting, err := json.Marshal(in.Targeting.Raw())
	if err != nil {
		return nil, fmt.Errorf("segmentación: %w", err)
	}
	promoted, err := json.Marshal(map[string]string{"pixel_id": in.PixelID, "custom_event_type": "PURCHASE"})
	if err != nil {
		return nil, fmt.Errorf("objeto promocionado: %w", err)
	}
	return url.Values{
		"campaign_id": {in.CampaignID}, "name": {strings.TrimSpace(in.Name)}, "status": {"PAUSED"},
		"daily_budget": {in.DailyBudget.MinorUnits()}, "billing_event": {"IMPRESSIONS"},
		"optimization_goal": {"OFFSITE_CONVERSIONS"}, "bid_strategy": {"LOWEST_COST_WITHOUT_CAP"},
		"promoted_object": {string(promoted)}, "targeting": {string(targeting)},
	}, nil
}

// postCreate hace el POST de creación y devuelve el id nuevo. Si Meta responde
// sin id, es un error de Meta: no se sabe qué creó.
func (c *Client) postCreate(ctx context.Context, path string, params url.Values, op string) (string, error) {
	body, err := c.post(ctx, path, params, op)
	if err != nil {
		return "", err
	}
	var r struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &r); err != nil || !domain.ValidMetaID(r.ID) {
		return "", domain.NewError(domain.KindUpstream, op, errors.New("meta no devolvió el id de lo creado"))
	}
	return r.ID, nil
}
