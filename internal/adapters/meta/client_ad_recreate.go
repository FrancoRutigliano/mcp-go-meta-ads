package meta

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// legacyFeature es la mejora vieja que la API v22+ rechaza al crear un anuncio
// (y /copies duplica el creativo con ella). Las mejoras sueltas siguen valiendo.
const legacyFeature = "standard_enhancements"

// creativeSourceFields es lo que hace falta para rearmar un creativo.
const creativeSourceFields = "name,creative{id,name,effective_object_story_id,object_story_spec,asset_feed_spec," +
	"url_tags,degrees_of_freedom_spec,contextual_multi_ads,instagram_user_id,source_instagram_media_id}"

// sourceAd es el anuncio a copiar, con su creativo. Los objetos se guardan
// crudos para mandarlos a Meta tal como vinieron.
type sourceAd struct {
	Name     string         `json:"name"`
	Creative sourceCreative `json:"creative"`
}

type sourceCreative struct {
	Name             string          `json:"name"`
	StoryID          string          `json:"effective_object_story_id"`
	StorySpec        json.RawMessage `json:"object_story_spec"`
	AssetFeed        json.RawMessage `json:"asset_feed_spec"`
	URLTags          string          `json:"url_tags"`
	Freedom          *freedomSpec    `json:"degrees_of_freedom_spec"`
	ContextualMulti  json.RawMessage `json:"contextual_multi_ads"`
	InstagramUserID  string          `json:"instagram_user_id"`
	InstagramMediaID string          `json:"source_instagram_media_id"`
}

type freedomSpec struct {
	Features map[string]json.RawMessage `json:"creative_features_spec"`
}

// hasLegacyFeature dice si el creativo tiene prendida la mejora vieja.
func (c sourceCreative) hasLegacyFeature() bool {
	if c.Freedom == nil {
		return false
	}
	raw, ok := c.Freedom.Features[legacyFeature]
	if !ok {
		return false
	}
	var f struct {
		Status string `json:"enroll_status"`
	}
	return json.Unmarshal(raw, &f) == nil && f.Status == "OPT_IN"
}

// needsRebuild dice si el anuncio no se puede copiar con /copies: tiene la
// mejora vieja, o es un post promocionado desde Instagram (Meta guarda un id
// viejo del post y la copia falla).
func (c sourceCreative) needsRebuild() bool {
	isInstagramPost := c.InstagramMediaID != "" && !isPresent(c.StorySpec)
	return c.hasLegacyFeature() || isInstagramPost
}

// readSourceAd lee el anuncio y su creativo.
func (c *Client) readSourceAd(ctx context.Context, adID, op string) (sourceAd, error) {
	body, err := c.get(ctx, adID, url.Values{"fields": {creativeSourceFields}}, op)
	if err != nil {
		return sourceAd{}, err
	}
	var ad sourceAd
	if err := json.Unmarshal(body, &ad); err != nil {
		return sourceAd{}, domain.NewError(domain.KindUpstream, op, errors.New("respuesta ilegible de Meta al leer el anuncio"))
	}
	return ad, nil
}

// recreateAd copia un anuncio que /copies no puede copiar (needsRebuild): arma un
// creativo igual sin la mejora vieja y crea con él un anuncio pausado en el conjunto
// destino (DECISIONES.md #44). Un creativo sin anuncio no se ve ni gasta.
func (c *Client) recreateAd(ctx context.Context, src sourceAd, destAdSetID, op string) (string, error) {
	params, err := creativeParams(src.Creative)
	if err != nil {
		return "", domain.NewError(domain.KindInvalidInput, op, err)
	}
	creativeID, err := c.postCreate(ctx, c.accountID+"/adcreatives", params, op)
	if err != nil {
		return "", err
	}
	ref, err := json.Marshal(map[string]string{"creative_id": creativeID})
	if err != nil {
		return "", domain.NewError(domain.KindUnknown, op, err)
	}
	ad := url.Values{
		"name": {src.Name + copySuffix}, "adset_id": {destAdSetID},
		"status": {"PAUSED"}, "creative": {string(ref)},
	}
	return c.postCreate(ctx, c.accountID+"/ads", ad, op)
}

// creativeParams arma el creativo nuevo con la misma publicación, textos y
// mejoras sueltas, sin la mejora vieja.
func creativeParams(cr sourceCreative) (url.Values, error) {
	p := url.Values{}
	if cr.Name != "" {
		p.Set("name", cr.Name+copySuffix)
	}
	if err := setSource(p, cr); err != nil {
		return nil, err
	}
	if cr.URLTags != "" {
		p.Set("url_tags", cr.URLTags)
	}
	setRaw(p, "contextual_multi_ads", cr.ContextualMulti)
	freedom, err := withoutLegacyFeature(cr.Freedom)
	if err != nil {
		return nil, err
	}
	if freedom != "" {
		p.Set("degrees_of_freedom_spec", freedom)
	}
	return p, nil
}

// setSource elige de dónde sale el contenido: la especificación completa (con
// sus variantes de texto) o la publicación de la página, con su cuenta de Instagram.
func setSource(p url.Values, cr sourceCreative) error {
	switch {
	case isPresent(cr.StorySpec):
		spec, err := withoutImageURL(cr.StorySpec)
		if err != nil {
			return err
		}
		p.Set("object_story_spec", spec)
		setRaw(p, "asset_feed_spec", cr.AssetFeed)
	case cr.StoryID != "":
		// La publicación de la página trae su llamada a la acción con el link;
		// desde el post de Instagram Meta pide un link que no se puede leer.
		p.Set("object_story_id", cr.StoryID)
		if cr.InstagramUserID != "" {
			p.Set("instagram_user_id", cr.InstagramUserID)
		}
	default:
		return errors.New("el creativo no dice de qué publicación sale: no se puede rearmar")
	}
	return nil
}

// withoutImageURL saca image_url cuando viene image_hash: Meta devuelve las
// dos al leer pero acepta una sola al crear.
func withoutImageURL(spec json.RawMessage) (string, error) {
	var s map[string]json.RawMessage
	if err := json.Unmarshal(spec, &s); err != nil {
		return "", fmt.Errorf("object_story_spec ilegible: %w", err)
	}
	for _, key := range []string{"video_data", "link_data"} {
		raw, ok := s[key]
		if !ok {
			continue
		}
		var data map[string]json.RawMessage
		if err := json.Unmarshal(raw, &data); err != nil {
			return "", fmt.Errorf("%s ilegible: %w", key, err)
		}
		if _, hasHash := data["image_hash"]; !hasHash {
			continue
		}
		clean := make(map[string]json.RawMessage, len(data))
		for k, v := range data {
			if k != "image_url" {
				clean[k] = v
			}
		}
		b, err := json.Marshal(clean)
		if err != nil {
			return "", err
		}
		s[key] = b
	}
	out, err := json.Marshal(s)
	return string(out), err
}

// withoutLegacyFeature devuelve las mejoras sin la vieja, o "" si no queda ninguna.
func withoutLegacyFeature(f *freedomSpec) (string, error) {
	if f == nil {
		return "", nil
	}
	kept := make(map[string]json.RawMessage, len(f.Features))
	for k, v := range f.Features {
		if k != legacyFeature {
			kept[k] = v
		}
	}
	if len(kept) == 0 {
		return "", nil
	}
	b, err := json.Marshal(freedomSpec{Features: kept})
	return string(b), err
}

func setRaw(p url.Values, key string, raw json.RawMessage) {
	if isPresent(raw) {
		p.Set(key, string(raw))
	}
}

func isPresent(raw json.RawMessage) bool {
	return len(raw) > 0 && string(raw) != "null"
}
