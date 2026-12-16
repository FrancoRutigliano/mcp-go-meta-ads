package approvalweb

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/creativeapp"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

// PathUpload es la página donde Franco sube fotos, videos y música al bucket
// desde el celular (DECISIONES.md #53).
const PathUpload = "/subir"

const (
	// maxUploadField acota cada campo de texto del formulario.
	maxUploadField = 1 << 10
	// maxUploadFields: code y folder; más que eso es un formulario raro.
	maxUploadFields = 3
	// uploadReadTimeout: un video de 200 MB desde el celular con mala señal.
	uploadReadTimeout = 15 * time.Minute
)

var errUploadForm = errors.New("el formulario llegó incompleto o en otro orden: recargá la página y probá de nuevo")

// Uploads sube un archivo de Franco (lo implementa *creativeapp.Service).
type Uploads interface {
	Upload(ctx context.Context, r creativeapp.UploadRequest) (creative.Object, error)
}

// WithUploads agrega la página para subir archivos al bucket.
func WithUploads(svc Uploads) Option {
	return func(h *handler, mux *http.ServeMux) {
		h.uploads = svc
		mux.HandleFunc(PathUpload, h.upload)
	}
}

func (h *handler) upload(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		token := r.URL.Query().Get("t")
		if link, ok := h.verify(w, token, SubjectUpload); ok {
			render(w, http.StatusOK, uploadTmpl, uploadView(token, link, ""))
		}
	case http.MethodPost:
		h.receiveUpload(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		renderError(w, http.StatusMethodNotAllowed, "Método no permitido.")
	}
}

// receiveUpload verifica el link de la URL antes de leer el cuerpo; después
// lee el formulario en orden: primero el código, al final el archivo, que
// pasa directo al servicio sin guardarse antes.
func (h *handler) receiveUpload(w http.ResponseWriter, r *http.Request) {
	if !h.sameOrigin(r) {
		h.log.Warn("subida de otro sitio rechazada", "origin", r.Header.Get("Origin"))
		renderError(w, http.StatusForbidden, "Este formulario sólo se puede enviar desde la misma página.")
		return
	}
	token := r.URL.Query().Get("t")
	link, ok := h.verify(w, token, SubjectUpload)
	if !ok {
		return
	}
	// El servidor no tiene ReadTimeout (las páginas y el MCP no lo necesitan):
	// esta ruta pone el suyo para que un envío lento no quede abierto siempre.
	if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(uploadReadTimeout)); err != nil {
		h.log.Warn("no se pudo poner el límite de tiempo de la subida", "error", err)
	}
	r.Body = http.MaxBytesReader(w, r.Body, creative.MaxUploadRequestBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		renderError(w, http.StatusBadRequest, "No se pudo leer el formulario.")
		return
	}
	fields, file, err := readUploadFields(mr)
	if err != nil {
		renderError(w, http.StatusBadRequest, err.Error())
		return
	}
	defer func() { _ = file.Close() }()
	h.storeUpload(r.Context(), w, upload{fields: fields, file: file, token: token, link: link, declared: r.ContentLength})
}

// upload es un envío ya leído hasta el archivo.
type upload struct {
	fields   url.Values
	file     *multipart.Part
	token    string
	link     Link
	declared int64
}

func (h *handler) storeUpload(ctx context.Context, w http.ResponseWriter, u upload) {
	file, token, link := u.file, u.token, u.link
	obj, err := h.uploads.Upload(ctx, creativeapp.UploadRequest{
		Folder: u.fields.Get("folder"), Filename: file.FileName(), Proof: strings.TrimSpace(u.fields.Get("code")),
		DeclaredSize: u.declared, Body: file})
	if err != nil {
		h.log.Warn("subida al bucket rechazada", "archivo", file.FileName(), "error", err)
		render(w, uploadStatus(err), uploadTmpl, uploadView(token, link, uploadMessage(err)))
		return
	}
	h.log.Info("archivo subido al bucket", "clave", obj.Key, "bytes", obj.Size)
	render(w, http.StatusOK, uploadDoneTmpl, uploadDone{Key: obj.Key, Size: creative.SizeText(obj.Size),
		Music: strings.HasPrefix(obj.Key, creative.PrefixMusic), Again: PathUpload + "?t=" + url.QueryEscape(token)})
}

// readUploadFields junta los campos de texto hasta el archivo. Un archivo
// antes del código se rechaza: el código se verifica antes de leerlo.
func readUploadFields(mr *multipart.Reader) (url.Values, *multipart.Part, error) {
	fields := url.Values{}
	for range maxUploadFields + 1 {
		p, err := mr.NextPart()
		if err != nil {
			return nil, nil, errUploadForm
		}
		if p.FormName() == "file" {
			if fields.Get("code") == "" || fields.Get("folder") == "" {
				_ = p.Close()
				return nil, nil, errUploadForm
			}
			return fields, p, nil
		}
		value, err := io.ReadAll(io.LimitReader(p, maxUploadField+1))
		_ = p.Close()
		if err != nil || len(value) > maxUploadField {
			return nil, nil, errUploadForm
		}
		fields.Set(p.FormName(), string(value))
	}
	return nil, nil, errUploadForm
}

func uploadMessage(err error) string {
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return "El archivo es demasiado grande: " + creative.UploadLimitsText() + "."
	}
	return userMessage(err)
}

func uploadStatus(err error) int {
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return http.StatusRequestEntityTooLarge
	}
	return statusFor(err)
}

type uploadPage struct {
	Token   string
	Expires string
	Limits  string
	Error   string
}

func uploadView(token string, link Link, msg string) uploadPage {
	return uploadPage{Token: token, Expires: link.ExpiresAt.In(argentina).Format("02/01 15:04"),
		Limits: creative.UploadLimitsText(), Error: msg}
}

type uploadDone struct {
	Key, Size, Again string
	Music            bool
}

var (
	// El código va antes que el archivo en el formulario (el navegador manda
	// los campos en ese orden), pero se ve después: con order se muestra
	// primero el archivo para que el código no venza mientras se elige.
	uploadTmpl = mustTemplate(`{{template "head" "Subir archivo"}}
<h1>Subir un archivo al bucket</h1>
{{with .Error}}<p class="err">{{.}}</p>{{end}}
<form method="post" action="` + PathUpload + `?t={{.Token}}" enctype="multipart/form-data" style="display:flex;flex-direction:column">
<div style="order:3"><label for="code">Código de Google Authenticator</label>
<input class="code" id="code" name="code" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" autocomplete="one-time-code" required></div>
<fieldset style="order:1;border:0;padding:0;margin:0"><legend style="font-weight:600;margin:.9rem 0 .35rem">Qué es</legend>
<label style="font-weight:400;margin:.2rem 0"><input type="radio" name="folder" value="ads" checked style="width:auto"> Foto o video para un anuncio (.jpg, .png, .mp4, .mov)</label>
<label style="font-weight:400;margin:.2rem 0"><input type="radio" name="folder" value="music" style="width:auto"> Música sin derechos (.mp3, .m4a, .wav)</label></fieldset>
<div style="order:2"><label for="file">Archivo</label>
<input id="file" name="file" type="file" accept=".jpg,.jpeg,.png,.mp4,.mov,.mp3,.m4a,.wav" required style="font-size:1rem"></div>
<button type="submit" style="order:4">Subir</button></form>
<p class="note">Límites: {{.Limits}}. Cada archivo pide un código nuevo. El link sirve para varias subidas y vence el {{.Expires}}.</p>
</body></html>`)

	uploadDoneTmpl = mustTemplate(`{{template "head" "Archivo subido"}}<h1>Archivo subido</h1>
<dl><dt>Clave</dt><dd>{{.Key}}</dd><dt>Tamaño</dt><dd>{{.Size}}</dd></dl>
<p>{{if .Music}}Duet ya lo puede usar como music_key en mix_creative_audio.{{else}}Duet ya lo puede usar como creative_key en propose_new_ad.{{end}}</p>
<p><a href="{{.Again}}">Subir otro</a></p></body></html>`)
)
