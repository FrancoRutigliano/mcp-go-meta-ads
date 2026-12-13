package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// copySuffix marca en el nombre que la copia la hizo el MCP.
const copySuffix = " - copia MCP"

// renameOptions renombra sólo lo copiado de arriba (el anuncio, o el conjunto
// sin tocar los nombres de sus anuncios).
var renameOptions = func() string {
	b, _ := json.Marshal(map[string]string{"rename_strategy": "ONLY_TOP_LEVEL_RENAME", "rename_suffix": copySuffix})
	return string(b)
}()

// CopyAd copia un anuncio a otro conjunto. La copia nace pausada y usa el
// mismo creativo.
func (c *Client) CopyAd(ctx context.Context, adID, destAdSetID string) (string, error) {
	const op = "meta.CopyAd"
	if !domain.ValidMetaID(adID) || !domain.ValidMetaID(destAdSetID) {
		return "", domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("ids inválidos: %q → %q", adID, destAdSetID))
	}
	params := url.Values{"adset_id": {destAdSetID}, "status_option": {"PAUSED"}, "rename_options": {renameOptions}}
	return c.postCopy(ctx, adID, params, "copied_ad_id", op)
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
	return c.postCopy(ctx, adSetID, params, "copied_adset_id", op)
}

func (c *Client) postCopy(ctx context.Context, id string, params url.Values, field, op string) (string, error) {
	body, err := c.post(ctx, id+"/copies", params, op)
	if err != nil {
		return "", err
	}
	var r map[string]any
	if err := json.Unmarshal(body, &r); err != nil {
		return "", domain.NewError(domain.KindUpstream, op, fmt.Errorf("respuesta ilegible de Meta al copiar"))
	}
	copied, _ := r[field].(string)
	if !domain.ValidMetaID(copied) {
		return "", domain.NewError(domain.KindUpstream, op, fmt.Errorf("Meta no devolvió el id de la copia"))
	}
	return copied, nil
}
