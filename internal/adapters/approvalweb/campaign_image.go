package approvalweb

import (
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// PathCampaignImage es la imagen principal de un mail de campaña. Es
// pública: la piden los clientes de mail de cada persona, sin token. Sólo
// sirve la imagen que la campaña tiene hoy (lo cuida campaignapp.Image),
// nunca otro archivo del bucket.
const PathCampaignImage = "/img-campana"

const (
	// imageCacheSeconds: la imagen de una versión no cambia (otra imagen es
	// otra marca k), así que los clientes de mail la pueden guardar un día.
	imageCacheSeconds = 86400
	// maxImageStreams es lo más que se sirve a la vez: la ruta es pública y
	// cada pedido lee la base y el bucket; con 90 mails por día alcanza.
	maxImageStreams = 16
)

// imageSlots limita los pedidos simultáneos de imágenes de todo el servidor.
var imageSlots = make(chan struct{}, maxImageStreams)

// CampaignImage es el link público de la imagen principal de una versión.
func (l Links) CampaignImage(campaignID int64, label, token string) string {
	q := url.Values{"c": {strconv.FormatInt(campaignID, 10)}, "v": {label}, "k": {token}}
	return l.base + PathCampaignImage + "?" + q.Encode()
}

func (h *handler) campaignImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "método no permitido", http.StatusMethodNotAllowed)
		return
	}
	select {
	case imageSlots <- struct{}{}:
		defer func() { <-imageSlots }()
	default:
		w.Header().Set("Retry-After", "5")
		http.Error(w, "ocupado", http.StatusServiceUnavailable)
		return
	}
	q := r.URL.Query()
	id, err := strconv.ParseInt(q.Get("c"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	body, obj, err := h.campaigns.Image(r.Context(), id, q.Get("v"), q.Get("k"))
	switch {
	case domain.KindOf(err) == domain.KindNotFound:
		http.NotFound(w, r)
		return
	case err != nil:
		h.log.Error("imagen del mail de campaña", "campana_id", id, "error", err)
		http.Error(w, "no disponible", http.StatusServiceUnavailable)
		return
	}
	defer body.Close()
	hd := w.Header()
	hd.Set("Content-Type", obj.ContentType)
	hd.Set("Cache-Control", "public, max-age="+strconv.Itoa(imageCacheSeconds))
	// La imagen la muestran otros sitios (Gmail, Outlook): se puede incrustar.
	hd.Set("Cross-Origin-Resource-Policy", "cross-origin")
	if r.Method == http.MethodHead {
		return
	}
	if _, err := io.Copy(w, body); err != nil {
		h.log.Warn("imagen del mail de campaña cortada", "campana_id", id, "error", err)
	}
}
