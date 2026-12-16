package approvalweb

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// Rutas de los mails de recuperación de carritos (DECISIONES.md #46).
const (
	PathRecoveryEmail = "/aprobar-mail"
	PathUnsubscribe   = "/baja"

	// unsubscribeLinkTTL: el link de baja tiene que andar aunque el mail se
	// lea meses después.
	unsubscribeLinkTTL = 5 * 365 * 24 * time.Hour
)

// Recovery son los casos de uso de los mails (lo implementa
// *recoveryapp.Service).
type Recovery interface {
	Get(ctx context.Context, id int64) (recovery.Email, error)
	Approve(ctx context.Context, id int64, proof string) (recovery.Email, error)
	Unsubscribe(ctx context.Context, emailID int64) (string, error)
	// Preview es el mail armado tal cual va a llegar, ya escapado.
	Preview(e recovery.Email) (template.HTML, error)
}

// Option agrega páginas opcionales al handler.
type Option func(*handler, *http.ServeMux)

// WithRecovery agrega la aprobación de mails de recuperación y la baja.
func WithRecovery(svc Recovery) Option {
	return func(h *handler, mux *http.ServeMux) {
		h.recovery = svc
		mux.HandleFunc(PathRecoveryEmail, h.approveEmail)
		mux.HandleFunc(PathUnsubscribe, h.unsubscribe)
	}
}

func (h *handler) approveEmail(w http.ResponseWriter, r *http.Request) {
	token, ok := h.readToken(w, r)
	if !ok {
		return
	}
	link, ok := h.verify(w, token, SubjectRecoveryEmail)
	if !ok {
		return
	}
	e, err := h.recovery.Get(r.Context(), link.ID)
	if err != nil {
		h.failEmail(w, err)
		return
	}
	view := emailView(e, token, link)
	if view.Preview, err = h.recovery.Preview(e); err != nil {
		h.log.Error("vista previa del mail de recuperación", "mail_id", link.ID, "error", err)
		h.failEmail(w, err)
		return
	}
	if r.Method == http.MethodGet || !view.Pending {
		render(w, http.StatusOK, emailTmpl, view)
		return
	}
	done, err := h.recovery.Approve(r.Context(), link.ID, strings.TrimSpace(r.PostForm.Get("code")))
	if err != nil {
		h.log.Warn("mail de recuperación no aprobado", "mail_id", link.ID, "error", err)
		view.Error = emailMessage(err)
		render(w, statusFor(err), emailTmpl, view)
		return
	}
	h.log.Info("mail de recuperación aprobado", "mail_id", link.ID, "checkout_id", done.CheckoutID, "estado", string(done.Status),
		"detalle", done.Detail)
	render(w, http.StatusOK, doneTmpl, outcomeView(done))
}

// unsubscribe: GET muestra el botón; POST da de baja. El POST también es el
// pedido de un clic que mandan los programas de mail (RFC 8058).
func (h *handler) unsubscribe(w http.ResponseWriter, r *http.Request) {
	token, ok := h.readToken(w, r)
	if !ok {
		return
	}
	link, ok := h.verify(w, token, SubjectUnsubscribe)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		render(w, http.StatusOK, unsubscribeTmpl, token)
		return
	}
	if _, err := h.recovery.Unsubscribe(r.Context(), link.ID); err != nil {
		h.failEmail(w, err)
		return
	}
	h.log.Info("baja de mails de recuperación", "mail_id", link.ID)
	render(w, http.StatusOK, doneTmpl, doneView{Title: "Listo", Message: "No te vamos a mandar más mails de este tipo."})
}

func (h *handler) failEmail(w http.ResponseWriter, err error) {
	if domain.KindOf(err) == domain.KindNotFound {
		renderError(w, http.StatusNotFound, "El mail no existe.")
		return
	}
	h.log.Error("página de mails de recuperación", "error", err)
	renderError(w, http.StatusInternalServerError, "Algo falló de nuestro lado. Probá de nuevo en un rato.")
}

// emailMessage: los frenos y el código se muestran tal cual; el resto no.
func emailMessage(err error) string {
	for _, known := range []error{recovery.ErrDailyCapReached, recovery.ErrApprovalExpired, recovery.ErrNotPending} {
		if errors.Is(err, known) {
			return err.Error()
		}
	}
	return userMessage(err)
}

type emailPage struct {
	IDText    string
	Rows      []row
	Preview   template.HTML
	Pending   bool
	StateText string
	Detail    string // por qué no salió, si no salió
	Token     string
	Expires   string
	Error     string
}

var emailStatusLabels = map[recovery.Status]string{
	recovery.StatusPending:   "espera tu aprobación",
	recovery.StatusSending:   "se está mandando",
	recovery.StatusSent:      "ya se mandó",
	recovery.StatusUncertain: "se intentó mandar y no se sabe si salió",
	recovery.StatusSkipped:   "no se mandó",
	recovery.StatusFailed:    "no se pudo mandar",
	recovery.StatusExpired:   "venció sin aprobarse",
}

// couponText cuenta el cupón del mail (DECISIONES.md #55).
func couponText(e recovery.Email) string {
	switch {
	case e.CouponPercent == 0:
		return "sin cupón"
	case e.CouponCode != "":
		return fmt.Sprintf("%d %% con el código %s (creado en Tiendanube, un solo uso)", e.CouponPercent, e.CouponCode)
	}
	return fmt.Sprintf("%d %% con el código %s: se crea en Tiendanube cuando aprobás, de un solo uso y por %d días "+
		"(si ese código ya existe, se usa uno parecido)", e.CouponPercent, e.CouponCodePreview(), recovery.CouponValidDays)
}

func emailView(e recovery.Email, token string, link Link) emailPage {
	rows := []row{
		{"Para", strings.TrimSpace(e.ContactName + " <" + e.To + ">")},
		{"Carrito", strconv.FormatInt(e.CheckoutID, 10) + " · " + pesosWord(domain.Money{Cents: e.CheckoutTotal})},
		{"Productos", strings.Join(e.ProductNames(), ", ")},
		{"Cupón", couponText(e)},
		{"Asunto", e.Subject},
	}
	return emailPage{
		IDText: strconv.FormatInt(e.ID, 10), Rows: rows,
		Pending: e.Status == recovery.StatusPending, StateText: emailStatusLabels[e.Status], Detail: e.Detail,
		Token: token, Expires: link.ExpiresAt.In(argentina).Format("02/01 15:04"),
	}
}

func outcomeView(e recovery.Email) doneView {
	switch e.Status {
	case recovery.StatusSent:
		return doneView{Title: "Mail enviado", Message: "Le mandamos el mail a " + e.To + "."}
	case recovery.StatusSkipped:
		return doneView{Title: "No se mandó", Message: "No se mandó porque " + e.Detail + "."}
	case recovery.StatusUncertain:
		return doneView{Title: "En duda", Message: "Se intentó mandar pero no se sabe si salió. No se va a reintentar: " + e.Detail}
	default:
		return doneView{Title: "No se pudo mandar", Message: e.Detail + ". Duet puede proponer otro mail para este carrito."}
	}
}

// pesosWord es el monto con la palabra pesos: 29.900 pesos.
func pesosWord(m domain.Money) string {
	return strings.TrimPrefix(pesosLabel(m), "$") + " pesos"
}

var (
	emailTmpl = mustTemplate(`{{template "head" (printf "Mail #%s" .IDText)}}
<h1>Mail de recuperación #{{.IDText}}</h1>
{{with .Error}}<p class="err">{{.}}</p>{{end}}
<dl>{{range .Rows}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>{{end}}</dl>
<p class="note">Así le llega el mail:</p>
<div style="border:1px solid #8886;border-radius:.5rem;overflow:hidden;margin:.5rem 0 1rem">{{.Preview}}</div>
{{if .Pending}}<form method="post" action="` + PathRecoveryEmail + `">
<input type="hidden" name="t" value="{{.Token}}">
<label for="code">Código de Google Authenticator</label>
<input class="code" id="code" name="code" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" autocomplete="one-time-code" required autofocus>
<button type="submit">Aprobar y mandar</button></form>
<p class="note">Se manda una sola vez, justo después de aprobar. El link vence el {{.Expires}}.</p>
{{else}}<p>Este mail {{.StateText}}.</p>{{with .Detail}}<p class="err">Motivo: {{.}}</p>{{end}}{{end}}
</body></html>`)

	unsubscribeTmpl = mustTemplate(`{{template "head" "Darse de baja"}}
<h1>Darse de baja</h1>
<p>Si confirmás, Más Hats no te va a mandar más mails sobre carritos que dejaste sin terminar.</p>
<form method="post" action="` + PathUnsubscribe + `">
<input type="hidden" name="t" value="{{.}}">
<button type="submit">Confirmar la baja</button></form>
</body></html>`)
)
