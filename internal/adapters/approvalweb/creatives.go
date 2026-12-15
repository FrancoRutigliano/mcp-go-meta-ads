package approvalweb

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

// PathCreativeDeletion es la página donde Franco aprueba borrar un archivo
// del bucket (DECISIONES.md #48).
const PathCreativeDeletion = "/aprobar-borrado"

// Creatives son los casos de uso del borrado (lo implementa
// *creativeapp.Service).
type Creatives interface {
	Get(ctx context.Context, id int64) (creative.Deletion, error)
	Approve(ctx context.Context, id int64, proof string) (creative.Deletion, error)
	ViewURL(ctx context.Context, key string) (string, error)
}

// WithCreatives agrega la aprobación de borrados del bucket.
func WithCreatives(svc Creatives) Option {
	return func(h *handler, mux *http.ServeMux) {
		h.creatives = svc
		mux.HandleFunc(PathCreativeDeletion, h.approveDeletion)
	}
}

func (h *handler) approveDeletion(w http.ResponseWriter, r *http.Request) {
	token, ok := h.readToken(w, r)
	if !ok {
		return
	}
	link, ok := h.verify(w, token, SubjectCreativeDeletion)
	if !ok {
		return
	}
	d, err := h.creatives.Get(r.Context(), link.ID)
	if err != nil {
		h.failDeletion(w, err)
		return
	}
	view := deletionView(d, token, link)
	if view.Pending {
		// Sin el link igual se puede aprobar: el archivo se ve desde Duet.
		if view.ViewURL, err = h.creatives.ViewURL(r.Context(), d.Key); err != nil {
			h.log.Warn("link para ver el archivo a borrar", "borrado_id", d.ID, "error", err)
		}
	}
	if r.Method == http.MethodGet || !view.Pending {
		render(w, http.StatusOK, deletionTmpl, view)
		return
	}
	done, err := h.creatives.Approve(r.Context(), link.ID, strings.TrimSpace(r.PostForm.Get("code")))
	if err != nil {
		h.log.Warn("borrado del bucket no aprobado", "borrado_id", link.ID, "error", err)
		view.Error = deletionMessage(err)
		render(w, statusFor(err), deletionTmpl, view)
		return
	}
	h.log.Info("borrado del bucket aprobado", "borrado_id", link.ID, "clave", done.Key, "estado", string(done.Status), "detalle", done.Detail)
	render(w, http.StatusOK, doneTmpl, deletionOutcome(done))
}

func (h *handler) failDeletion(w http.ResponseWriter, err error) {
	if domain.KindOf(err) == domain.KindNotFound {
		renderError(w, http.StatusNotFound, "El pedido de borrado no existe.")
		return
	}
	h.log.Error("página de borrado del bucket", "error", err)
	renderError(w, http.StatusInternalServerError, "Algo falló de nuestro lado. Probá de nuevo en un rato.")
}

// deletionMessage: los frenos se muestran tal cual; el resto no.
func deletionMessage(err error) string {
	for _, known := range []error{creative.ErrInUse, creative.ErrExpired, creative.ErrNotPending} {
		if errors.Is(err, known) {
			return err.Error()
		}
	}
	if domain.KindOf(err) == domain.KindUpstream {
		return "No se pudo confirmar en Meta que ningún anuncio activo use el archivo. Probá de nuevo en un rato."
	}
	return userMessage(err)
}

type deletionPage struct {
	IDText    string
	Rows      []row
	ViewURL   string
	Pending   bool
	StateText string
	Detail    string
	Token     string
	Expires   string
	Error     string
}

var deletionStatusLabels = map[creative.Status]string{
	creative.StatusPending: "espera tu aprobación",
	creative.StatusDeleted: "ya se borró",
	creative.StatusFailed:  "no se pudo borrar",
	creative.StatusExpired: "venció sin aprobarse",
}

func deletionView(d creative.Deletion, token string, link Link) deletionPage {
	rows := []row{
		{"Archivo", d.Key},
		{"Tamaño", creative.SizeText(d.Size)},
		{"Motivo", d.Reason},
		{"Propuesto", d.ProposedAt.In(argentina).Format("02/01 15:04")},
	}
	return deletionPage{
		IDText: strconv.FormatInt(d.ID, 10), Rows: rows,
		Pending: d.Status == creative.StatusPending, StateText: deletionStatusLabels[d.Status], Detail: d.Detail,
		Token: token, Expires: link.ExpiresAt.In(argentina).Format("02/01 15:04"),
	}
}

func deletionOutcome(d creative.Deletion) doneView {
	if d.Status == creative.StatusDeleted {
		return doneView{Title: "Archivo borrado", Message: "Se borró " + d.Key + " del bucket."}
	}
	return doneView{Title: "No se pudo borrar", Message: d.Detail + ". Duet puede proponerlo de nuevo."}
}

var deletionTmpl = mustTemplate(`{{template "head" (printf "Borrado #%s" .IDText)}}
<h1>Borrar un archivo del bucket</h1>
{{with .Error}}<p class="err">{{.}}</p>{{end}}
<dl>{{range .Rows}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>{{end}}</dl>
{{with .ViewURL}}<p><a href="{{.}}" target="_blank" rel="noopener noreferrer">Ver el archivo</a> <span class="note">(el link dura 15 minutos)</span></p>{{end}}
{{if .Pending}}<form method="post" action="` + PathCreativeDeletion + `">
<input type="hidden" name="t" value="{{.Token}}">
<label for="code">Código de Google Authenticator</label>
<input class="code" id="code" name="code" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" autocomplete="one-time-code" required autofocus>
<button type="submit">Aprobar y borrar</button></form>
<p class="note">No se puede deshacer. Antes de borrar se vuelve a revisar que ningún anuncio activo lo use. El link vence el {{.Expires}}.</p>
{{else}}<p>Este borrado {{.StateText}}.</p>{{with .Detail}}<p class="err">Motivo: {{.}}</p>{{end}}{{end}}
</body></html>`)
