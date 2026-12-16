package approvalweb

import (
	"context"
	"errors"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
)

// Rutas del mail post compra (DECISIONES.md #60).
const (
	PathPurchaseTemplate    = "/aprobar-mail-compra"
	PathPurchaseStop        = "/apagar-mail-compra"
	PathPurchaseUnsubscribe = "/baja-compra"
)

// PurchaseMails son los casos de uso del mail post compra (lo implementa
// *purchasemailapp.Service).
type PurchaseMails interface {
	GetTemplate(ctx context.Context, id int64) (purchasemail.Template, error)
	Approve(ctx context.Context, id int64, proof string) (purchasemail.Template, error)
	Stop(ctx context.Context, id int64, proof string) (purchasemail.Template, error)
	Unsubscribe(ctx context.Context, mailID int64) (string, error)
	// Preview es la plantilla aplicada a un pedido de ejemplo, ya escapada.
	Preview(t purchasemail.Template) (template.HTML, error)
}

// WithPurchaseMail agrega activar y apagar el mail post compra, y su baja.
func WithPurchaseMail(svc PurchaseMails) Option {
	return func(h *handler, mux *http.ServeMux) {
		h.purchase = svc
		mux.HandleFunc(PathPurchaseTemplate, h.purchaseTemplate)
		mux.HandleFunc(PathPurchaseStop, h.purchaseStop)
		mux.HandleFunc(PathPurchaseUnsubscribe, h.purchaseUnsubscribe)
	}
}

type purchasePage struct {
	Action, Title, Button, Note string
	Rows                        []row
	Preview                     template.HTML
	Open                        bool // se puede aprobar
	StateText                   string
	Token, Expires, Error       string
}

func (h *handler) purchaseTemplate(w http.ResponseWriter, r *http.Request) {
	h.purchasePageFor(w, r, SubjectPurchaseTemplate, purchasemail.TemplatePending, h.purchase.Approve,
		"Mail post compra: activar", "Aprobar y activar",
		"Desde que aprobás, cada compra pagada recibe este mail con su cupón. Si había otra plantilla activa, esta la reemplaza.")
}

func (h *handler) purchaseStop(w http.ResponseWriter, r *http.Request) {
	h.purchasePageFor(w, r, SubjectPurchaseStop, purchasemail.TemplateActive, h.purchase.Stop,
		"Mail post compra: apagar", "Apagar",
		"Si lo apagás, las compras nuevas dejan de recibir el mail. Los cupones que ya salieron siguen valiendo.")
}

type purchaseAction func(ctx context.Context, id int64, proof string) (purchasemail.Template, error)

func (h *handler) purchasePageFor(w http.ResponseWriter, r *http.Request, want Subject, openStatus purchasemail.TemplateStatus,
	act purchaseAction, title, button, note string) {
	token, ok := h.readToken(w, r)
	if !ok {
		return
	}
	link, ok := h.verify(w, token, want)
	if !ok {
		return
	}
	t, err := h.purchase.GetTemplate(r.Context(), link.ID)
	if err != nil {
		h.failPurchase(w, err)
		return
	}
	view := purchaseView(t, token, link, openStatus)
	view.Action, view.Title, view.Button, view.Note = pathFor(want), title, button, note
	if view.Preview, err = h.purchase.Preview(t); err != nil {
		h.failPurchase(w, err)
		return
	}
	if r.Method == http.MethodGet || !view.Open {
		render(w, http.StatusOK, purchaseTmpl, view)
		return
	}
	done, err := act(r.Context(), link.ID, strings.TrimSpace(r.PostForm.Get("code")))
	if err != nil {
		h.log.Warn("mail post compra: pedido rechazado", "plantilla_id", link.ID, "accion", string(want), "error", err)
		view.Error = purchaseMessage(err)
		render(w, statusFor(err), purchaseTmpl, view)
		return
	}
	h.log.Info("mail post compra: plantilla cambiada", "plantilla_id", link.ID, "estado", string(done.Status))
	if done.Status == purchasemail.TemplateActive {
		render(w, http.StatusOK, doneTmpl, doneView{Title: "Activado",
			Message: "Desde ahora cada compra pagada recibe este mail con su cupón. Sale en los 15 minutos siguientes al pago."})
		return
	}
	render(w, http.StatusOK, doneTmpl, doneView{Title: "Apagado", Message: "Las compras nuevas ya no reciben el mail post compra."})
}

// purchaseUnsubscribe: GET muestra el botón; POST da de baja (también el
// pedido de un clic de los programas de mail, RFC 8058).
func (h *handler) purchaseUnsubscribe(w http.ResponseWriter, r *http.Request) {
	token, ok := h.readToken(w, r)
	if !ok {
		return
	}
	link, ok := h.verify(w, token, SubjectPurchaseUnsubscribe)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		render(w, http.StatusOK, purchaseUnsubscribeTmpl, token)
		return
	}
	if _, err := h.purchase.Unsubscribe(r.Context(), link.ID); err != nil {
		h.failPurchase(w, err)
		return
	}
	h.log.Info("baja de mails post compra", "mail_id", link.ID)
	render(w, http.StatusOK, doneTmpl, doneView{Title: "Listo", Message: "No te vamos a mandar más mails de Más Hats."})
}

func (h *handler) failPurchase(w http.ResponseWriter, err error) {
	if domain.KindOf(err) == domain.KindNotFound {
		renderError(w, http.StatusNotFound, "No existe.")
		return
	}
	h.log.Error("página del mail post compra", "error", err)
	renderError(w, http.StatusInternalServerError, "Algo falló de nuestro lado. Probá de nuevo en un rato.")
}

func purchaseMessage(err error) string {
	for _, known := range []error{purchasemail.ErrNotPending, purchasemail.ErrApprovalExpired, purchasemail.ErrNotActive} {
		if errors.Is(err, known) {
			return err.Error()
		}
	}
	return userMessage(err)
}

var templateStatusLabels = map[purchasemail.TemplateStatus]string{
	purchasemail.TemplatePending:  "espera tu aprobación",
	purchasemail.TemplateActive:   "está activa",
	purchasemail.TemplateReplaced: "fue reemplazada por otra",
	purchasemail.TemplateStopped:  "está apagada",
}

func purchaseView(t purchasemail.Template, token string, link Link, openStatus purchasemail.TemplateStatus) purchasePage {
	rows := []row{
		{"Plantilla", "#" + strconv.FormatInt(t.ID, 10)},
		{"Asunto", t.Subject},
		{"Quién lo recibe", "cada pedido pagado desde que la activás, si la persona aceptó recibir novedades y no se dio de baja; uno solo por pedido"},
		{"Cupón", strconv.Itoa(purchasemail.CouponPercent) + " % para la próxima compra, con el nombre de la persona, de un solo uso y por " +
			strconv.Itoa(purchasemail.CouponValidDays) + " días. Se crea en Tiendanube cuando sale cada mail"},
	}
	if t.ApprovedAt != nil {
		rows = append(rows, row{"Activa desde", t.ApprovedAt.In(argentina).Format("02/01/2006 15:04")})
	}
	return purchasePage{
		Rows: rows, Open: t.Status == openStatus, StateText: templateStatusLabels[t.Status],
		Token: token, Expires: link.ExpiresAt.In(argentina).Format("02/01 15:04"),
	}
}

func pathFor(s Subject) string {
	if s == SubjectPurchaseStop {
		return PathPurchaseStop
	}
	return PathPurchaseTemplate
}

var (
	purchaseTmpl = mustTemplate(`{{template "head" .Title}}
<h1>{{.Title}}</h1>
{{with .Error}}<p class="err">{{.}}</p>{{end}}
<dl>{{range .Rows}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>{{end}}</dl>
<p class="note">Así le llega a una clienta de ejemplo (cada persona ve su nombre, sus productos y su cupón):</p>
<div style="border:1px solid #8886;border-radius:.5rem;overflow:hidden;margin:.5rem 0 1rem">{{.Preview}}</div>
{{if .Open}}<form method="post" action="{{.Action}}">
<input type="hidden" name="t" value="{{.Token}}">
<label for="code">Código de Google Authenticator</label>
<input class="code" id="code" name="code" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" autocomplete="one-time-code" required autofocus>
<button type="submit">{{.Button}}</button></form>
<p class="note">{{.Note}} El link vence el {{.Expires}}.</p>
{{else}}<p>Esta plantilla {{.StateText}}.</p>{{end}}
</body></html>`)

	purchaseUnsubscribeTmpl = mustTemplate(`{{template "head" "Darse de baja"}}
<h1>Darse de baja</h1>
<p>Si confirmás, Más Hats no te va a mandar más mails.</p>
<form method="post" action="` + PathPurchaseUnsubscribe + `">
<input type="hidden" name="t" value="{{.}}">
<button type="submit">Confirmar la baja</button></form>
</body></html>`)
)
