package approvalweb

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// Rutas públicas de la página. Quedan fuera del login del MCP: las protegen
// el link firmado y el código de 6 dígitos.
const (
	PathApprove  = "/aprobar"
	PathDailyCap = "/tope"

	maxFormBytes = 4 << 10
	// approvedVia es lo que la página manda como approved_by; lo que se guarda
	// es la identidad que devuelve el verificador del código.
	approvedVia = "página de aprobación"
)

// Paths son todas las rutas públicas de las páginas. El servidor las monta
// fuera del login del MCP; una página apagada responde 404 desde acá.
func Paths() []string {
	return []string{PathApprove, PathDailyCap, PathRecoveryEmail, PathUnsubscribe, PathCreativeDeletion,
		PathUpload, PathRecoveryBatch, PathPurchaseTemplate, PathPurchaseStop, PathPurchaseUnsubscribe,
		PathCampaignApprove, PathCampaignStop, PathCampaignUnsubscribe, PathCampaignTestUnsubscribe, PathCampaignImage,
		PathMailQuota}
}

// Registry son los casos de uso que usa la página (lo implementa
// *registryapp.Service).
type Registry interface {
	GetRecommendation(ctx context.Context, id int64) (registry.Recommendation, error)
	ApproveRecommendation(ctx context.Context, id int64, by, proof string) (registry.Recommendation, error)
	PeekSpendGuard(ctx context.Context) (registry.SpendGuard, bool, error)
	SetDailyCap(ctx context.Context, cap domain.Money, by, proof string) (registry.SpendGuard, error)
}

type handler struct {
	signer    *Signer
	reg       Registry
	recovery  Recovery        // nil = sin mails de recuperación
	creatives Creatives       // nil = sin borrados del bucket
	uploads   Uploads         // nil = sin página de subida
	batches   RecoveryBatches // nil = sin aprobación por lote
	purchase  PurchaseMails   // nil = sin mail post compra
	campaigns Campaigns       // nil = sin mail de campaña
	quota     MailQuota       // nil = sin página de cupos
	origin    string          // esquema y host de PUBLIC_URL, sin barra final
	log       *slog.Logger
}

// NewHandler arma las páginas: aprobar una recomendación, fijar el tope y las
// que agreguen las opciones. publicURL es PUBLIC_URL: los formularios sólo se
// aceptan desde ese origen.
func NewHandler(signer *Signer, reg Registry, publicURL string, log *slog.Logger, opts ...Option) http.Handler {
	h := &handler{signer: signer, reg: reg, origin: originOf(publicURL), log: log}
	mux := http.NewServeMux()
	mux.HandleFunc(PathApprove, h.approve)
	mux.HandleFunc(PathDailyCap, h.dailyCap)
	for _, o := range opts {
		o(h, mux)
	}
	return securityHeaders(mux)
}

func (h *handler) approve(w http.ResponseWriter, r *http.Request) {
	token, ok := h.readToken(w, r)
	if !ok {
		return
	}
	link, ok := h.verify(w, token, SubjectRecommendation)
	if !ok {
		return
	}
	rec, err := h.reg.GetRecommendation(r.Context(), link.ID)
	if err != nil {
		h.fail(w, err, "no se pudo leer la recomendación")
		return
	}
	view := recView(rec, token, link)
	if r.Method == http.MethodGet || !view.Pending {
		render(w, http.StatusOK, approveTmpl, view)
		return
	}
	approved, err := h.reg.ApproveRecommendation(r.Context(), link.ID, approvedVia, strings.TrimSpace(r.PostForm.Get("code")))
	if err != nil {
		h.log.Warn("aprobación rechazada en la página", "recomendacion_id", link.ID, "error", err)
		view.Error = userMessage(err)
		render(w, statusFor(err), approveTmpl, view)
		return
	}
	h.log.Info("recomendación aprobada desde la página", "recomendacion_id", link.ID, "aprobada_por", approved.ApprovedBy)
	render(w, http.StatusOK, doneTmpl, doneView{Title: "Aprobada", Message: "La recomendación #" + view.IDText + " quedó aprobada. Duet ya puede ejecutarla: la aprobación sirve para una sola ejecución y vence en 48 horas."})
}

func (h *handler) dailyCap(w http.ResponseWriter, r *http.Request) {
	token, ok := h.readToken(w, r)
	if !ok {
		return
	}
	link, ok := h.verify(w, token, SubjectDailyCap)
	if !ok {
		return
	}
	guard, _, err := h.reg.PeekSpendGuard(r.Context())
	if err != nil {
		h.fail(w, err, "no se pudo leer el control de gasto")
		return
	}
	view := capView(guard, token, link)
	if r.Method == http.MethodGet {
		render(w, http.StatusOK, capTmpl, view)
		return
	}
	view.Amount = r.PostForm.Get("amount")
	amount, err := parsePesos(view.Amount)
	if err != nil {
		view.Error = err.Error()
		render(w, http.StatusUnprocessableEntity, capTmpl, view)
		return
	}
	saved, err := h.reg.SetDailyCap(r.Context(), amount, approvedVia, strings.TrimSpace(r.PostForm.Get("code")))
	if err != nil {
		h.log.Warn("tope rechazado en la página", "error", err)
		view.Error = userMessage(err)
		render(w, statusFor(err), capTmpl, view)
		return
	}
	h.log.Info("tope diario fijado desde la página", "tope_ars", saved.DailyCap.Pesos())
	render(w, http.StatusOK, doneTmpl, doneView{Title: "Tope fijado", Message: "Desde hoy el tope de gasto diario es " + pesosLabel(saved.DailyCap) + "."})
}

// readToken saca el token de la URL (GET) o del formulario (POST). Un POST de
// otro sitio se corta acá, antes de gastar un intento de código.
func (h *handler) readToken(w http.ResponseWriter, r *http.Request) (string, bool) {
	switch r.Method {
	case http.MethodGet:
		return r.URL.Query().Get("t"), true
	case http.MethodPost:
		if !h.sameOrigin(r) {
			h.log.Warn("pedido de otro sitio rechazado en la página de aprobación", "origin", r.Header.Get("Origin"))
			renderError(w, http.StatusForbidden, "Este formulario sólo se puede enviar desde la misma página.")
			return "", false
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
		if err := r.ParseForm(); err != nil {
			renderError(w, http.StatusBadRequest, "No se pudo leer el formulario.")
			return "", false
		}
		if t := r.PostForm.Get("t"); t != "" {
			return t, true
		}
		// La baja de un clic (RFC 8058) llega por POST con el token en la URL.
		return r.URL.Query().Get("t"), true
	default:
		w.Header().Set("Allow", "GET, POST")
		renderError(w, http.StatusMethodNotAllowed, "Método no permitido.")
		return "", false
	}
}

func (h *handler) verify(w http.ResponseWriter, token string, want Subject) (Link, bool) {
	link, err := h.signer.Verify(token)
	switch {
	case errors.Is(err, ErrLinkExpired):
		renderError(w, http.StatusGone, "El link venció. Pedile a Duet uno nuevo.")
		return Link{}, false
	case err != nil || link.Subject != want:
		renderError(w, http.StatusNotFound, "El link no es válido. Pedile a Duet uno nuevo.")
		return Link{}, false
	}
	return link, true
}

func (h *handler) fail(w http.ResponseWriter, err error, what string) {
	if domain.KindOf(err) == domain.KindNotFound {
		renderError(w, http.StatusNotFound, "La recomendación no existe.")
		return
	}
	h.log.Error("página de aprobación: "+what, "error", err)
	renderError(w, http.StatusInternalServerError, "Algo falló de nuestro lado. Probá de nuevo en un rato.")
}

// sameOrigin rechaza envíos de otros sitios. Compara contra PUBLIC_URL y no
// contra el Host del pedido, que depende del proxy. Si faltan Sec-Fetch-Site
// y Origin (cliente viejo), alcanza con el token firmado del formulario.
func (h *handler) sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	origin := r.Header.Get("Origin")
	return origin == "" || (h.origin != "" && originOf(origin) == h.origin)
}

// originOf devuelve esquema://host de una URL, o "" si no es una URL absoluta.
func originOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// userMessage arma lo que ve Franco. Sólo los errores de los frenos y del
// verificador se muestran tal cual; el resto queda en el log.
func userMessage(err error) string {
	var guard *registry.GuardError
	if errors.As(err, &guard) || errors.Is(err, registryapp.ErrApprovalUnverified) {
		return err.Error()
	}
	if errors.Is(err, registry.ErrConflict) {
		return "La recomendación cambió de estado mientras la mirabas. Recargá la página."
	}
	if kind := domain.KindOf(err); kind == domain.KindInvalidInput {
		return err.Error()
	}
	return "Algo falló de nuestro lado. Probá de nuevo en un rato."
}

func statusFor(err error) int {
	var guard *registry.GuardError
	switch {
	case errors.As(err, &guard), errors.Is(err, registry.ErrConflict), domain.KindOf(err) == domain.KindInvalidInput:
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

// securityHeaders: sin caché (el token va en la URL), sin referer hacia otros
// sitios, sin marcos, sin scripts. Referrer-Policy es same-origin y no
// no-referrer: con no-referrer el navegador manda Origin: null en el POST del
// formulario y sameOrigin lo rechaza.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src https:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("Strict-Transport-Security", "max-age=31536000")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		next.ServeHTTP(w, r)
	})
}
