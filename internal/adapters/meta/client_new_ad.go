package meta

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// UploadAdImage sube una imagen a la biblioteca de la cuenta y devuelve su
// hash, que es como la nombra un creativo. Subir no gasta ni se ve.
func (c *Client) UploadAdImage(ctx context.Context, name string, data []byte) (string, error) {
	const op = "meta.UploadAdImage"
	body, err := c.post(ctx, c.accountID+"/adimages", url.Values{
		"bytes": {base64.StdEncoding.EncodeToString(data)}, "name": {name},
	}, op)
	if err != nil {
		return "", err
	}
	var r struct {
		Images map[string]struct {
			Hash string `json:"hash"`
		} `json:"images"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return "", domain.NewError(domain.KindUpstream, op, errors.New("respuesta ilegible de Meta al subir la imagen"))
	}
	for _, img := range r.Images {
		if img.Hash != "" {
			return img.Hash, nil
		}
	}
	return "", domain.NewError(domain.KindUpstream, op, errors.New("meta no devolvió el hash de la imagen"))
}

// UploadAdVideo le pide a Meta que baje el video de fileURL (una URL firmada
// del bucket) y devuelve su id. Meta lo procesa después: ver VideoStatus.
func (c *Client) UploadAdVideo(ctx context.Context, name, fileURL string) (string, error) {
	const op = "meta.UploadAdVideo"
	return c.postCreate(ctx, c.accountID+"/advideos", url.Values{"file_url": {fileURL}, "name": {name}}, op)
}

// VideoStatus es el estado del procesamiento: ready, processing o error.
func (c *Client) VideoStatus(ctx context.Context, videoID string) (string, error) {
	const op = "meta.VideoStatus"
	body, err := c.get(ctx, videoID, url.Values{"fields": {"status"}}, op)
	if err != nil {
		return "", err
	}
	var r struct {
		Status struct {
			VideoStatus string `json:"video_status"`
		} `json:"status"`
	}
	if err := json.Unmarshal(body, &r); err != nil || r.Status.VideoStatus == "" {
		return "", domain.NewError(domain.KindUpstream, op, errors.New("respuesta ilegible de Meta al leer el video"))
	}
	return r.Status.VideoStatus, nil
}

// CreateAd crea el creativo y, con él, el anuncio pausado en el conjunto.
// Devuelve el id del anuncio. Si falla el anuncio, el creativo queda suelto:
// no se ve ni gasta.
func (c *Client) CreateAd(ctx context.Context, ad domain.NewAd) (string, error) {
	const op = "meta.CreateAd"
	spec, err := storySpec(ad)
	if err != nil {
		return "", domain.NewError(domain.KindUnknown, op, err)
	}
	creativeID, err := c.postCreate(ctx, c.accountID+"/adcreatives", url.Values{
		"name": {ad.Name}, "object_story_spec": {spec},
	}, op)
	if err != nil {
		return "", err
	}
	ref, err := json.Marshal(map[string]string{"creative_id": creativeID})
	if err != nil {
		return "", domain.NewError(domain.KindUnknown, op, err)
	}
	return c.postCreate(ctx, c.accountID+"/ads", url.Values{
		"name": {ad.Name}, "adset_id": {ad.AdSetID}, "status": {"PAUSED"}, "creative": {string(ref)},
	}, op)
}

type callToAction struct {
	Type  string            `json:"type"`
	Value map[string]string `json:"value"`
}

// storySpec arma la publicación del anuncio: imagen con link, o video con
// miniatura. La página y la cuenta de Instagram son las de la tienda.
func storySpec(ad domain.NewAd) (string, error) {
	cta := callToAction{Type: ad.CTA, Value: map[string]string{"link": ad.Link}}
	spec := map[string]any{"page_id": ad.PageID}
	if ad.InstagramUserID != "" {
		spec["instagram_user_id"] = ad.InstagramUserID
	}
	if ad.VideoID != "" {
		spec["video_data"] = map[string]any{
			"video_id": ad.VideoID, "image_hash": ad.ImageHash, "message": ad.PrimaryText, "title": ad.Headline,
			"call_to_action": cta,
		}
	} else {
		spec["link_data"] = map[string]any{
			"link": ad.Link, "image_hash": ad.ImageHash, "message": ad.PrimaryText, "name": ad.Headline,
			"call_to_action": cta,
		}
	}
	b, err := json.Marshal(spec)
	return string(b), err
}
