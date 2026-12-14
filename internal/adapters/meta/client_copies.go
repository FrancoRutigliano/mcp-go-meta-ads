package meta

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// copySuffix marca en el nombre que la copia la hizo el MCP.
const copySuffix = " - copia MCP"

// renameOptions renombra sólo lo copiado de arriba (el anuncio, o el conjunto
// sin tocar los nombres de sus anuncios).
const renameOptions = `{"rename_strategy":"ONLY_TOP_LEVEL_RENAME","rename_suffix":"` + copySuffix + `"}`

// copyReply es la respuesta de /copies: el id directo de la copia y, además,
// la lista de todo lo copiado (en una copia profunda, el conjunto y sus anuncios).
type copyReply struct {
	CopiedAdID    string `json:"copied_ad_id"`
	CopiedAdSetID string `json:"copied_adset_id"`
	Objects       []struct {
		SourceID string `json:"source_id"`
		CopiedID string `json:"copied_id"`
	} `json:"ad_object_ids"`
}

// copiedID devuelve el id de la copia de sourceID: el campo directo o, si
// falta, el objeto de ad_object_ids que viene de sourceID.
func (r copyReply) copiedID(sourceID string) string {
	if id := r.CopiedAdID + r.CopiedAdSetID; id != "" {
		return id
	}
	for _, o := range r.Objects {
		if o.SourceID == sourceID {
			return o.CopiedID
		}
	}
	return ""
}

// CopyAd copia un anuncio a otro conjunto. La copia nace pausada y usa el
// mismo creativo.
func (c *Client) CopyAd(ctx context.Context, adID, destAdSetID string) (string, error) {
	const op = "meta.CopyAd"
	if !domain.ValidMetaID(adID) || !domain.ValidMetaID(destAdSetID) {
		return "", domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("ids inválidos: %q → %q", adID, destAdSetID))
	}
	params := url.Values{"adset_id": {destAdSetID}, "status_option": {"PAUSED"}, "rename_options": {renameOptions}}
	return c.postCopy(ctx, adID, params, op)
}

// CopyAdSet copia un conjunto con sus anuncios a una campaña. Todo nace
// pausado.
func (c *Client) CopyAdSet(ctx context.Context, adSetID, destCampaignID string) (string, error) {
	const op = "meta.CopyAdSet"
	if !domain.ValidMetaID(adSetID) || !domain.ValidMetaID(destCampaignID) {
		return "", domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("ids inválidos: %q → %q", adSetID, destCampaignID))
	}
	params := url.Values{"campaign_id": {destCampaignID}, "deep_copy": {"true"},
		"status_option": {"PAUSED"}, "rename_options": {renameOptions}}
	return c.postCopy(ctx, adSetID, params, op)
}

func (c *Client) postCopy(ctx context.Context, id string, params url.Values, op string) (string, error) {
	body, err := c.post(ctx, id+"/copies", params, op)
	if err != nil {
		return "", err
	}
	var r copyReply
	if err := json.Unmarshal(body, &r); err != nil {
		return "", domain.NewError(domain.KindUpstream, op, errors.New("respuesta ilegible de Meta al copiar"))
	}
	copied := r.copiedID(id)
	if !domain.ValidMetaID(copied) {
		return "", domain.NewError(domain.KindUpstream, op, errors.New("meta no devolvió el id de la copia"))
	}
	return copied, nil
}
