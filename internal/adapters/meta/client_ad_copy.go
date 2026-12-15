package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// copyTextSuffix marca en el nombre del creativo que el texto lo cambió el MCP.
const copyTextSuffix = " - texto MCP"

// adCopyFields lee el anuncio y lo que hace falta para saber su texto.
const adCopyFields = adFields + ",creative{id,object_story_spec,asset_feed_spec}"

type rawAdCopy struct {
	rawAd
	Creative struct {
		ID        string          `json:"id"`
		StorySpec json.RawMessage `json:"object_story_spec"`
		AssetFeed json.RawMessage `json:"asset_feed_spec"`
	} `json:"creative"`
}

// storyTitleKey es dónde va el título en cada tipo de contenido editable.
var storyTitleKey = map[string]string{"link_data": "name", "video_data": "title"}

// storyDescriptionKey es dónde va la descripción del link en cada contenido.
var storyDescriptionKey = map[string]string{"link_data": "description", "video_data": "link_description"}

// GetAdCopy implementa ports.MetaReader: el anuncio y su texto actual.
func (c *Client) GetAdCopy(ctx context.Context, adID string) (domain.AdCopy, error) {
	const op = "meta.GetAdCopy"
	if !domain.ValidMetaID(adID) {
		return domain.AdCopy{}, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("id de anuncio inválido: %q", adID))
	}
	body, err := c.get(ctx, adID, url.Values{"fields": {adCopyFields}}, op)
	if err != nil {
		return domain.AdCopy{}, err
	}
	var raw rawAdCopy
	if err := json.Unmarshal(body, &raw); err != nil {
		return domain.AdCopy{}, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
	}
	out := domain.AdCopy{Ad: raw.toDomain(), CreativeID: raw.Creative.ID}
	texts, ok := readCopyTexts(raw.Creative.StorySpec, raw.Creative.AssetFeed)
	if ok {
		out.PrimaryTexts, out.Headlines, out.TextEditable = texts.primary, texts.headlines, true
	}
	return out, nil
}

// UpdateAdCopy implementa ports.MetaWriter: arma un creativo igual al del
// anuncio con el texto nuevo y se lo pone al anuncio. Devuelve el id del
// creativo nuevo (DECISIONES.md #45).
func (c *Client) UpdateAdCopy(ctx context.Context, adID string, change domain.CopyChange) (string, error) {
	const op = "meta.UpdateAdCopy"
	change = change.Normalize()
	if !domain.ValidMetaID(adID) {
		return "", domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("id de anuncio inválido: %q", adID))
	}
	if err := change.Validate(); err != nil {
		return "", domain.NewError(domain.KindInvalidInput, op, err)
	}
	src, err := c.readSourceAd(ctx, adID, op)
	if err != nil {
		return "", err
	}
	params, err := copyCreativeParams(src.Creative, change)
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
	if _, err := c.post(ctx, adID, url.Values{"creative": {string(ref)}}, op); err != nil {
		return "", err
	}
	return creativeID, nil
}

// copyCreativeParams es el creativo del anuncio (sin la mejora vieja) con el
// texto nuevo. Sólo se puede con contenido propio del creativo: el texto de una
// publicación es el de la publicación.
func copyCreativeParams(cr sourceCreative, change domain.CopyChange) (url.Values, error) {
	if !isPresent(cr.StorySpec) {
		return nil, domain.ErrCopyNotEditable
	}
	p, err := creativeParams(cr)
	if err != nil {
		return nil, err
	}
	spec, err := withCopy(json.RawMessage(p.Get("object_story_spec")), cr.AssetFeed, change)
	if err != nil {
		return nil, err
	}
	p.Set("object_story_spec", spec)
	p.Del("asset_feed_spec")
	if cr.Name != "" {
		p.Set("name", cr.Name+copyTextSuffix)
	}
	return p, nil
}

type copyTexts struct {
	primary, headlines []string
}

// readCopyTexts saca el texto actual: las variantes si las hay, si no el del
// contenido. ok es falso si el creativo no tiene contenido editable.
func readCopyTexts(specRaw, feedRaw json.RawMessage) (copyTexts, bool) {
	if !isPresent(specRaw) {
		return copyTexts{}, false
	}
	var spec map[string]json.RawMessage
	if json.Unmarshal(specRaw, &spec) != nil {
		return copyTexts{}, false
	}
	dataKey, data, ok := storyData(spec)
	if !ok {
		return copyTexts{}, false
	}
	var feed struct {
		Bodies []struct{ Text string } `json:"bodies"`
		Titles []struct{ Text string } `json:"titles"`
	}
	if isPresent(feedRaw) {
		_ = json.Unmarshal(feedRaw, &feed)
	}
	var out copyTexts
	for _, b := range feed.Bodies {
		out.primary = append(out.primary, b.Text)
	}
	for _, t := range feed.Titles {
		out.headlines = append(out.headlines, t.Text)
	}
	if len(out.primary) == 0 {
		out.primary = nonEmpty(stringField(data, "message"))
	}
	if len(out.headlines) == 0 {
		out.headlines = nonEmpty(stringField(data, storyTitleKey[dataKey]))
	}
	return out, true
}

// withCopy deja el creativo con un solo texto, puesto en el contenido: el
// pedido, o la primera variante del que no se toca. Las variantes se sacan:
// con una sola por campo Meta rechaza el creativo de variantes
// (DECISIONES.md #45).
func withCopy(specRaw, feedRaw json.RawMessage, change domain.CopyChange) (string, error) {
	var spec map[string]json.RawMessage
	if err := json.Unmarshal(specRaw, &spec); err != nil {
		return "", fmt.Errorf("object_story_spec ilegible: %w", err)
	}
	dataKey, data, ok := storyData(spec)
	if !ok {
		return "", domain.ErrCopyNotEditable
	}
	var feed struct {
		Bodies       []struct{ Text string } `json:"bodies"`
		Titles       []struct{ Text string } `json:"titles"`
		Descriptions []struct{ Text string } `json:"descriptions"`
	}
	if isPresent(feedRaw) {
		if err := json.Unmarshal(feedRaw, &feed); err != nil {
			return "", fmt.Errorf("asset_feed_spec ilegible: %w", err)
		}
	}
	first := func(vs []struct{ Text string }) string {
		if len(vs) > 0 {
			return vs[0].Text
		}
		return ""
	}
	texts := []struct{ key, want, variant string }{
		{"message", change.PrimaryText, first(feed.Bodies)},
		{storyTitleKey[dataKey], change.Headline, first(feed.Titles)},
		{storyDescriptionKey[dataKey], "", first(feed.Descriptions)},
	}
	for _, t := range texts {
		value := t.want
		if value == "" {
			value = t.variant
		}
		if value == "" {
			continue
		}
		quoted, err := json.Marshal(value)
		if err != nil {
			return "", err
		}
		data[t.key] = quoted
	}
	rawData, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	spec[dataKey] = rawData
	out, err := json.Marshal(spec)
	return string(out), err
}

// storyData devuelve el contenido editable del creativo (link_data o video_data).
func storyData(spec map[string]json.RawMessage) (string, map[string]json.RawMessage, bool) {
	for _, key := range []string{"link_data", "video_data"} {
		raw, ok := spec[key]
		if !ok {
			continue
		}
		var data map[string]json.RawMessage
		if json.Unmarshal(raw, &data) != nil {
			return "", nil, false
		}
		return key, data, true
	}
	return "", nil, false
}

func stringField(data map[string]json.RawMessage, key string) string {
	var s string
	if raw, ok := data[key]; ok && json.Unmarshal(raw, &s) == nil {
		return s
	}
	return ""
}

func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}
