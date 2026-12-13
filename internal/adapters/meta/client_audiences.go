package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

const (
	customAudienceFields = "id,name,subtype,account_id,approximate_count_lower_bound,approximate_count_upper_bound,delivery_status,operation_status"
	savedAudienceFields  = "id,name,approximate_count_lower_bound,approximate_count_upper_bound"
	statusOK             = 200
	secondsPerDay        = 86400
	// igEngagedEvent: toda persona que interactuó con la cuenta profesional.
	igEngagedEvent = "ig_business_profile_all"
	// igFollowEvent: quien sigue la cuenta (es el que usan los públicos
	// "Seguidores IG" que ya tiene la cuenta, con retención 0).
	igFollowEvent = "INSTAGRAM_PROFILE_FOLLOW"
	// unknownSize: Meta no informó el tamaño.
	unknownSize = -1
)

type metaStatus struct {
	Code        int    `json:"code"`
	Description string `json:"description"`
}

type rawCustomAudience struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Subtype         string     `json:"subtype"`
	AccountID       string     `json:"account_id"`
	Lower           *int64     `json:"approximate_count_lower_bound"`
	Upper           *int64     `json:"approximate_count_upper_bound"`
	DeliveryStatus  metaStatus `json:"delivery_status"`
	OperationStatus metaStatus `json:"operation_status"`
}

func (r rawCustomAudience) toDomain() domain.AudienceInfo {
	kind := domain.AudienceListCustom
	if r.Subtype == "LOOKALIKE" {
		kind = domain.AudienceListLookalike
	}
	low, high := sizeOrUnknown(r.Lower, r.Upper)
	a := domain.AudienceInfo{ID: r.ID, Name: r.Name, Kind: kind, Subtype: r.Subtype,
		SizeLow: low, SizeHigh: high, AccountID: r.AccountID,
		Ready: r.DeliveryStatus.Code == statusOK}
	switch {
	case r.DeliveryStatus.Code == 0:
		a.Status = "Meta no informó si se puede usar"
	case !a.Ready:
		a.Status = r.DeliveryStatus.Description
	case r.OperationStatus.Code != 0 && r.OperationStatus.Code != statusOK:
		a.Status = r.OperationStatus.Description
	}
	return a
}

// sizeOrUnknown: un tamaño que Meta no mandó es desconocido, no cero.
func sizeOrUnknown(low, high *int64) (int64, int64) {
	if low == nil || high == nil {
		return unknownSize, unknownSize
	}
	return *low, *high
}

type rawSavedAudience struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Lower *int64 `json:"approximate_count_lower_bound"`
	Upper *int64 `json:"approximate_count_upper_bound"`
}

// ListAudiences implementa ports.MetaReader: públicos personalizados, similares
// y guardados de la cuenta, en ese orden.
func (c *Client) ListAudiences(ctx context.Context) ([]domain.AudienceInfo, error) {
	const op = "meta.ListAudiences"
	custom, _, err := fetchAllPages[rawCustomAudience](ctx, c, c.accountID+"/customaudiences",
		url.Values{"fields": {customAudienceFields}}, op)
	if err != nil {
		return nil, err
	}
	saved, _, err := fetchAllPages[rawSavedAudience](ctx, c, c.accountID+"/saved_audiences",
		url.Values{"fields": {savedAudienceFields}}, op)
	if err != nil {
		return nil, err
	}
	out := make([]domain.AudienceInfo, 0, len(custom)+len(saved))
	for _, r := range custom {
		out = append(out, r.toDomain())
	}
	for _, r := range saved {
		low, high := sizeOrUnknown(r.Lower, r.Upper)
		out = append(out, domain.AudienceInfo{ID: r.ID, Name: r.Name, Kind: domain.AudienceListSaved,
			SizeLow: low, SizeHigh: high, Ready: true})
	}
	return out, nil
}

// GetCustomAudience implementa ports.MetaReader. Rechaza la respuesta si Meta
// devolvió otro objeto que el pedido.
func (c *Client) GetCustomAudience(ctx context.Context, id string) (domain.AudienceInfo, error) {
	const op = "meta.GetCustomAudience"
	if !domain.ValidMetaID(id) {
		return domain.AudienceInfo{}, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("id de público inválido: %q", id))
	}
	body, err := c.get(ctx, id, url.Values{"fields": {customAudienceFields}}, op)
	if err != nil {
		return domain.AudienceInfo{}, err
	}
	var r rawCustomAudience
	if err := json.Unmarshal(body, &r); err != nil {
		return domain.AudienceInfo{}, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
	}
	if r.ID != id {
		return domain.AudienceInfo{}, domain.NewError(domain.KindNotFound, op, fmt.Errorf("%s no es un público de esta cuenta", id))
	}
	return r.toDomain(), nil
}

// GetAudienceSources implementa ports.MetaReader: píxeles disponibles y cuentas
// de Instagram de la cuenta publicitaria.
func (c *Client) GetAudienceSources(ctx context.Context) (domain.AudienceSources, error) {
	const op = "meta.GetAudienceSources"
	pixels, _, err := fetchAllPages[struct {
		ID          string `json:"id"`
		Unavailable bool   `json:"is_unavailable"`
	}](ctx, c, c.accountID+"/adspixels", url.Values{"fields": {"id,is_unavailable"}}, op)
	if err != nil {
		return domain.AudienceSources{}, err
	}
	igs, _, err := fetchAllPages[struct {
		ID string `json:"id"`
	}](ctx, c, c.accountID+"/instagram_accounts", url.Values{"fields": {"id"}}, op)
	if err != nil {
		return domain.AudienceSources{}, err
	}
	var s domain.AudienceSources
	for _, p := range pixels {
		if !p.Unavailable {
			s.PixelIDs = append(s.PixelIDs, p.ID)
		}
	}
	for _, ig := range igs {
		s.InstagramIDs = append(s.InstagramIDs, ig.ID)
	}
	return s, nil
}

// CreateCustomAudience implementa ports.MetaWriter: crea un público y devuelve
// su id. Valida todo antes de llamar a Meta.
func (c *Client) CreateCustomAudience(ctx context.Context, in domain.NewAudience) (string, error) {
	const op = "meta.CreateCustomAudience"
	params, err := audienceParams(in)
	if err != nil {
		return "", domain.NewError(domain.KindInvalidInput, op, err)
	}
	body, err := c.post(ctx, c.accountID+"/customaudiences", params, op)
	if err != nil {
		return "", err
	}
	var r struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &r); err != nil || !domain.ValidMetaID(r.ID) {
		return "", domain.NewError(domain.KindUpstream, op, fmt.Errorf("Meta no devolvió el id del público creado"))
	}
	return r.ID, nil
}

func audienceParams(in domain.NewAudience) (url.Values, error) {
	if err := in.Spec.Validate(); err != nil {
		return nil, err
	}
	if in.Name == "" || !domain.ValidMetaID(in.SourceID) {
		return nil, fmt.Errorf("faltan el nombre o una fuente válida")
	}
	params := url.Values{"name": {in.Name}}
	if in.Description != "" {
		params.Set("description", in.Description)
	}
	if in.Spec.Kind == domain.AudienceLookalike {
		if in.SourceID != in.Spec.OriginID {
			return nil, fmt.Errorf("el origen no coincide con el aprobado")
		}
		spec, _ := json.Marshal(map[string]any{"ratio": float64(in.Spec.Percent) / 100, "country": in.Spec.Country})
		params.Set("subtype", "LOOKALIKE")
		params.Set("origin_audience_id", in.SourceID)
		params.Set("lookalike_spec", string(spec))
		return params, nil
	}
	rule, err := retentionRule(in)
	if err != nil {
		return nil, err
	}
	params.Set("rule", rule)
	params.Set("prefill", "true")
	return params, nil
}

// retentionRule arma la regla de Meta: la gente que hizo el evento en la
// fuente durante los últimos N días.
func retentionRule(in domain.NewAudience) (string, error) {
	sourceType, event, seconds := "pixel", in.Spec.Kind.PixelEvent(), in.Spec.Days*secondsPerDay
	switch in.Spec.Kind {
	case domain.AudienceIGEngaged:
		sourceType, event = "ig_business", igEngagedEvent
	case domain.AudienceIGFollowers:
		sourceType, event, seconds = "ig_business", igFollowEvent, 0
	}
	rule := map[string]any{"inclusions": map[string]any{
		"operator": "or",
		"rules": []any{map[string]any{
			"event_sources":     []any{map[string]string{"type": sourceType, "id": in.SourceID}},
			"retention_seconds": seconds,
			"filter": map[string]any{"operator": "and", "filters": []any{
				map[string]string{"field": "event", "operator": "eq", "value": event},
			}},
		}},
	}}
	b, err := json.Marshal(rule)
	if err != nil {
		return "", fmt.Errorf("regla: %w", err)
	}
	return string(b), nil
}
