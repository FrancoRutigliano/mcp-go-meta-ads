package meta

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

const (
	targetingFields = "id,name,status,campaign_id,targeting"
	searchLimit     = "20"
)

var searchCountry = regexp.MustCompile(`^[A-Z]{2}$`)

// GetAdSetTargeting implementa ports.MetaReader: el conjunto con su
// segmentación entera, tal como la tiene Meta.
func (c *Client) GetAdSetTargeting(ctx context.Context, id string) (domain.AdSetTargeting, error) {
	const op = "meta.GetAdSetTargeting"
	if !domain.ValidMetaID(id) {
		return domain.AdSetTargeting{}, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("id de conjunto inválido: %q", id))
	}
	body, err := c.get(ctx, id, url.Values{"fields": {targetingFields}}, op)
	if err != nil {
		return domain.AdSetTargeting{}, err
	}
	var r struct {
		ID         string         `json:"id"`
		Name       string         `json:"name"`
		Status     string         `json:"status"`
		CampaignID string         `json:"campaign_id"`
		Targeting  map[string]any `json:"targeting"`
	}
	// UseNumber: los números desconocidos vuelven exactos al reescribir.
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&r); err != nil {
		return domain.AdSetTargeting{}, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
	}
	if r.ID != id || r.CampaignID == "" {
		return domain.AdSetTargeting{}, domain.NewError(domain.KindNotFound, op, fmt.Errorf("%w: %s", domain.ErrWrongEntity, id))
	}
	t := domain.NewTargeting(r.Targeting)
	if !t.HasLocation() {
		// Meta siempre tiene ubicación: si no vino, la lectura está incompleta.
		return domain.AdSetTargeting{}, domain.NewError(domain.KindUpstream, op, fmt.Errorf("Meta no devolvió la segmentación completa de %s", id))
	}
	return domain.AdSetTargeting{ID: r.ID, Name: r.Name, Status: domain.CampaignStatus(r.Status),
		CampaignID: r.CampaignID, Targeting: t}, nil
}

// UpdateAdSetTargeting implementa ports.MetaWriter: manda la segmentación
// entera (Meta la reemplaza completa).
func (c *Client) UpdateAdSetTargeting(ctx context.Context, id string, t domain.Targeting) error {
	const op = "meta.UpdateAdSetTargeting"
	if !domain.ValidMetaID(id) {
		return domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("id de conjunto inválido: %q", id))
	}
	b, err := json.Marshal(t.Raw())
	if err != nil {
		return domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("segmentación: %w", err))
	}
	_, err = c.post(ctx, id, url.Values{"targeting": {string(b)}}, op)
	return err
}

type rawSearchResult struct {
	ID          string   `json:"id"`
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Path        []string `json:"path"`
	Region      string   `json:"region"`
	CountryName string   `json:"country_name"`
	Lower       *int64   `json:"audience_size_lower_bound"`
	Upper       *int64   `json:"audience_size_upper_bound"`
}

func (r rawSearchResult) toDomain() domain.TargetingOption {
	low, high := sizeOrUnknown(r.Lower, r.Upper)
	o := domain.TargetingOption{ID: r.ID, Name: r.Name, SizeLow: low, SizeHigh: high}
	if r.Key != "" {
		o.ID = r.Key
	}
	switch {
	case len(r.Path) > 0:
		o.Detail = strings.Join(r.Path, " > ")
	case r.Region != "":
		o.Detail = r.Region + ", " + r.CountryName
	default:
		o.Detail = r.CountryName
	}
	return o
}

// SearchTargeting implementa ports.MetaReader: busca intereses, regiones o
// ciudades y devuelve el id o la clave que pide la segmentación.
func (c *Client) SearchTargeting(ctx context.Context, s domain.TargetingSearch) ([]domain.TargetingOption, error) {
	const op = "meta.SearchTargeting"
	params, err := searchParams(s)
	if err != nil {
		return nil, domain.NewError(domain.KindInvalidInput, op, err)
	}
	body, err := c.get(ctx, "search", params, op)
	if err != nil {
		return nil, err
	}
	var env struct {
		Data []rawSearchResult `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
	}
	out := make([]domain.TargetingOption, 0, len(env.Data))
	for _, r := range env.Data {
		out = append(out, r.toDomain())
	}
	return out, nil
}

func searchParams(s domain.TargetingSearch) (url.Values, error) {
	query := strings.TrimSpace(s.Query)
	if !s.Kind.Valid() || query == "" {
		return nil, fmt.Errorf("hace falta un tipo (interest, region o city) y un texto a buscar")
	}
	params := url.Values{"q": {query}, "limit": {searchLimit}}
	if s.Kind == domain.SearchInterest {
		params.Set("type", "adinterest")
		return params, nil
	}
	if !searchCountry.MatchString(s.Country) {
		return nil, fmt.Errorf("el país va en 2 letras (ej. AR)")
	}
	params.Set("type", "adgeolocation")
	params.Set("location_types", fmt.Sprintf(`["%s"]`, s.Kind))
	params.Set("country_code", s.Country)
	return params, nil
}
