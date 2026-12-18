package approvalweb

import (
	"context"
	"errors"
	"html/template"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/app/campaignapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
)

// Rutas del mail de campaña (DECISIONES.md #62).
const (
	PathCampaignApprove     = "/aprobar-campana"
	PathCampaignStop        = "/frenar-campana"
	PathCampaignUnsubscribe = "/baja-campana"
	// PathCampaignTestUnsubscribe es la baja del mail de prueba (DECISIONES.md #63).
	PathCampaignTestUnsubscribe = "/baja-prueba"
)

// Campaigns son los casos de uso del mail de campaña (lo implementa
// *campaignapp.Service).
type Campaigns interface {
	Get(ctx context.Context, id int64) (mailcampaign.Campaign, error)
	// Approve pide, además del código, la huella de la prueba que Franco
	// marcó como vista (DECISIONES.md #63).
	Approve(ctx context.Context, id int64, proof, seen string) (mailcampaign.Campaign, error)
	Stop(ctx context.Context, id int64, proof string) (mailcampaign.Campaign, error)
	Unsubscribe(ctx context.Context, recipientID int64) error
	AudienceSize(ctx context.Context, c mailcampaign.Campaign) (int, error)
	Preview(ctx context.Context, c mailcampaign.Campaign) ([]campaignapp.VersionPreview, error)
	TestState(ctx context.Context, c mailcampaign.Campaign) (campaignapp.TestState, error)
	// Image abre la imagen principal de una versión, para el link público.
	Image(ctx context.Context, campaignID int64, label, token string) (io.ReadCloser, creative.Object, error)
}

// WithCampaigns agrega aprobar y frenar el mail de campaña, su baja y su imagen.
func WithCampaigns(svc Campaigns) Option {
	return func(h *handler, mux *http.ServeMux) {
		h.campaigns = svc
		mux.HandleFunc(PathCampaignApprove, h.campaignApprove)
		mux.HandleFunc(PathCampaignStop, h.campaignStop)
		mux.HandleFunc(PathCampaignUnsubscribe, h.campaignUnsubscribe)
		mux.HandleFunc(PathCampaignTestUnsubscribe, h.campaignTestUnsubscribe)
		mux.HandleFunc(PathCampaignImage, h.campaignImage)
	}
}

type campaignPage struct {
	Action, Title, Button, Note string
	Rows                        []row
	Previews                    []campaignapp.VersionPreview
	Open                        bool
	StateText                   string
	Token, Expires, Error       string
	// Test es la prueba obligatoria; sólo en la página de aprobar.
	Test *testView
}

// testView es lo que la página dice de la prueba. Sin Ready no hay check ni
// lugar para el código.
type testView struct {
	Ready       bool
	Outdated    bool
	Fingerprint string
	SentAt      string
}

// campaignForm es lo que manda el formulario.
type campaignForm struct {
	Code string
	Seen string // huella de la prueba marcada como vista
}

type campaignAction func(ctx context.Context, id int64, f campaignForm) (mailcampaign.Campaign, error)

func (h *handler) campaignApprove(w http.ResponseWriter, r *http.Request) {
	approve := func(ctx context.Context, id int64, f campaignForm) (mailcampaign.Campaign, error) {
		return h.campaigns.Approve(ctx, id, f.Code, f.Seen)
	}
	h.campaignPageFor(w, r, SubjectCampaignApprove, mailcampaign.StatusPending, approve,
		"Mail de campaña: aprobar", "Aprobar y programar",
		"Al aprobar se arma el grupo, se parte en dos mitades al azar y se crean los cupones en Tiendanube. Los mails salen solos los días y horas de arriba.")
}

func (h *handler) campaignStop(w http.ResponseWriter, r *http.Request) {
	stop := func(ctx context.Context, id int64, f campaignForm) (mailcampaign.Campaign, error) {
		return h.campaigns.Stop(ctx, id, f.Code)
	}
	h.campaignPageFor(w, r, SubjectCampaignStop, mailcampaign.StatusSending, stop,
		"Mail de campaña: frenar", "Frenar",
		"Si la frenás, no sale ningún mail más de esta campaña. Los cupones que ya salieron siguen valiendo hasta su fecha.")
}

func (h *handler) campaignPageFor(w http.ResponseWriter, r *http.Request, want Subject, openStatus mailcampaign.Status,
	act campaignAction, title, button, note string) {
	token, ok := h.readToken(w, r)
	if !ok {
		return
	}
	link, ok := h.verify(w, token, want)
	if !ok {
		return
	}
	c, err := h.campaigns.Get(r.Context(), link.ID)
	if err != nil {
		h.failCampaign(w, err)
		return
	}
	view := campaignView(c, token, link, openStatus)
	view.Action, view.Title, view.Button, view.Note = campaignPathFor(want), title, button, note
	if err := h.fillCampaignPage(r.Context(), c, want == SubjectCampaignApprove, &view); err != nil {
		h.failCampaign(w, err)
		return
	}
	if r.Method == http.MethodGet || !view.Open {
		render(w, http.StatusOK, campaignTmpl, view)
		return
	}
	done, err := act(r.Context(), link.ID, campaignForm{Code: strings.TrimSpace(r.PostForm.Get("code")),
		Seen: strings.TrimSpace(r.PostForm.Get("prueba"))})
	if err != nil {
		h.log.Warn("mail de campaña: pedido rechazado", "campana_id", link.ID, "accion", string(want), "error", err)
		view.Error = campaignMessage(err)
		if view.Test != nil && errors.Is(err, mailcampaign.ErrTestOutdated) {
			// La campaña cambió mientras la página estaba abierta: el check viejo ya no sirve.
			if ferr := h.fillTest(r.Context(), c, &view); ferr != nil {
				h.failCampaign(w, ferr)
				return
			}
		}
		render(w, statusFor(err), campaignTmpl, view)
		return
	}
	h.log.Info("mail de campaña: estado cambiado", "campana_id", link.ID, "estado", string(done.Status), "personas", done.Recipients)
	if done.Status == mailcampaign.StatusSending {
		render(w, http.StatusOK, doneTmpl, doneView{Title: "Programada",
			Message: "Quedaron " + strconv.Itoa(done.Recipients) + " personas en el grupo. Los mails salen solos desde el " +
				done.StartDate.Format("02/01") + "."})
		return
	}
	render(w, http.StatusOK, doneTmpl, doneView{Title: "Frenada", Message: "No sale ningún mail más de esta campaña."})
}

// fillCampaignPage agrega las vistas previas y, si está pendiente, cuántas
// personas entrarían hoy y, en la página de aprobar, la prueba.
func (h *handler) fillCampaignPage(ctx context.Context, c mailcampaign.Campaign, approving bool, view *campaignPage) error {
	previews, err := h.campaigns.Preview(ctx, c)
	if err != nil {
		return err
	}
	view.Previews = previews
	if c.Status != mailcampaign.StatusPending {
		return nil
	}
	if approving {
		if err := h.fillTest(ctx, c, view); err != nil {
			return err
		}
	}
	n, err := h.campaigns.AudienceSize(ctx, c)
	switch {
	case err == nil:
		view.Rows = append(view.Rows, row{"Personas hoy", strconv.Itoa(n) + " (el número final se fija al aprobar)"})
	case domain.KindOf(err) == domain.KindInvalidInput:
		view.Rows = append(view.Rows, row{"Personas hoy", err.Error()})
	default:
		return err
	}
	return nil
}

// campaignUnsubscribe: GET muestra el botón; POST da de baja (también el
// pedido de un clic de los programas de mail, RFC 8058).
func (h *handler) campaignUnsubscribe(w http.ResponseWriter, r *http.Request) {
	token, ok := h.readToken(w, r)
	if !ok {
		return
	}
	link, ok := h.verify(w, token, SubjectCampaignUnsubscribe)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		render(w, http.StatusOK, campaignUnsubscribeTmpl, token)
		return
	}
	if err := h.campaigns.Unsubscribe(r.Context(), link.ID); err != nil {
		h.failCampaign(w, err)
		return
	}
	h.log.Info("baja de mails de campaña", "destinatario_id", link.ID)
	render(w, http.StatusOK, doneTmpl, doneView{Title: "Listo", Message: "No te vamos a mandar más mails de Más Hats."})
}

// fillTest pone el estado de la prueba obligatoria: con prueba del
// contenido de hoy, el check; si no, el aviso y sin lugar para el código.
func (h *handler) fillTest(ctx context.Context, c mailcampaign.Campaign, view *campaignPage) error {
	st, err := h.campaigns.TestState(ctx, c)
	if err != nil {
		return err
	}
	view.Test = &testView{Ready: st.Ready(), Outdated: st.Found && !st.Ready(), Fingerprint: st.Current,
		SentAt: st.Last.CreatedAt.In(argentina).Format("02/01 15:04")}
	return nil
}

// campaignTestUnsubscribe es la baja del mail de prueba: la misma página que
// ve una clienta, pero confirmar no da de baja a nadie.
func (h *handler) campaignTestUnsubscribe(w http.ResponseWriter, r *http.Request) {
	token, ok := h.readToken(w, r)
	if !ok {
		return
	}
	if _, ok := h.verify(w, token, SubjectCampaignTestUnsubscribe); !ok {
		return
	}
	if r.Method == http.MethodGet {
		render(w, http.StatusOK, campaignTestUnsubscribeTmpl, token)
		return
	}
	render(w, http.StatusOK, doneTmpl, doneView{Title: "Era una prueba",
		Message: "No se dio de baja a nadie. En el mail real, este botón da de baja a la persona."})
}

func (h *handler) failCampaign(w http.ResponseWriter, err error) {
	if domain.KindOf(err) == domain.KindNotFound {
		renderError(w, http.StatusNotFound, "No existe.")
		return
	}
	h.log.Error("página del mail de campaña", "error", err)
	renderError(w, http.StatusInternalServerError, "Algo falló de nuestro lado. Probá de nuevo en un rato.")
}

func campaignMessage(err error) string {
	for _, known := range []error{mailcampaign.ErrNotPending, mailcampaign.ErrApprovalExpired, mailcampaign.ErrNotSending,
		mailcampaign.ErrNoRecipients, mailcampaign.ErrOutOfStock, mailcampaign.ErrInvalid,
		mailcampaign.ErrTestMissing, mailcampaign.ErrTestOutdated, mailcampaign.ErrTestNotChecked} {
		if errors.Is(err, known) {
			return err.Error()
		}
	}
	return userMessage(err)
}

var campaignStatusLabels = map[mailcampaign.Status]string{
	mailcampaign.StatusPending: "espera tu aprobación",
	mailcampaign.StatusSending: "se está mandando",
	mailcampaign.StatusDone:    "ya terminó",
	mailcampaign.StatusStopped: "está frenada",
}

var variableLabels = map[mailcampaign.Variable]string{
	mailcampaign.VarNone:    "nada: una sola versión",
	mailcampaign.VarSubject: "el asunto",
	mailcampaign.VarContent: "el contenido",
	mailcampaign.VarOffer:   "la oferta",
	mailcampaign.VarHour:    "el horario",
}

func campaignView(c mailcampaign.Campaign, token string, link Link, openStatus mailcampaign.Status) campaignPage {
	rows := []row{
		{"Campaña", "#" + strconv.FormatInt(c.ID, 10) + " · " + c.Name},
		{"Qué se prueba", variableLabels[c.Variable]},
		{"Grupo", c.Segment.Describe() + ". Quedan afuera los que se dieron de baja y los que recibieron otra campaña en los últimos " +
			strconv.Itoa(mailcampaign.RecentlyMailedDays) + " días"},
		{"Por día", strconv.Itoa(c.DailyLimit) + " mails (" + strconv.Itoa(c.PerVersionQuota()) + " por versión, el mismo día)"},
		{"Arranca", c.StartDate.Format("02/01/2006") + skipText(c)},
		{"Envío", versionsHours(c)},
	}
	if c.HasOffer() {
		rows = append(rows, row{"Cupón", offersText(c)})
	}
	rows = append(rows, row{"Ventas", "se cuentan las compras pagadas por el grupo hasta " +
		strconv.Itoa(mailcampaign.SalesWindowDays) + " días después de su mail"})
	if c.Recipients > 0 {
		rows = append(rows, row{"Personas", strconv.Itoa(c.Recipients)})
	}
	if c.Detail != "" {
		rows = append(rows, row{"Nota", c.Detail})
	}
	return campaignPage{Rows: rows, Open: c.Status == openStatus, StateText: campaignStatusLabels[c.Status],
		Token: token, Expires: link.ExpiresAt.In(argentina).Format("02/01 15:04")}
}

func skipText(c mailcampaign.Campaign) string {
	if len(c.SkipDates) == 0 {
		return ""
	}
	days := make([]string, len(c.SkipDates))
	for i, d := range c.SkipDates {
		days[i] = d.Format("02/01")
	}
	return "; no sale el " + strings.Join(days, ", ")
}

func versionsHours(c mailcampaign.Campaign) string {
	parts := make([]string, len(c.Versions))
	for i, v := range c.Versions {
		parts[i] = "versión " + v.Label + " desde las " + strconv.Itoa(v.SendHour) + " h"
	}
	return strings.Join(parts, "; ")
}

func offersText(c mailcampaign.Campaign) string {
	var parts []string
	for _, v := range c.Versions {
		switch v.Offer.Kind {
		case mailcampaign.OfferPercent:
			parts = append(parts, "versión "+v.Label+": "+strconv.Itoa(v.Offer.Percent)+" % con el código "+v.Offer.Code)
		case mailcampaign.OfferFreeShipping:
			parts = append(parts, "versión "+v.Label+": envío gratis (el más barato) con el código "+v.Offer.Code)
		default:
			parts = append(parts, "versión "+v.Label+": sin cupón")
		}
	}
	end := "vale " + strconv.Itoa(c.CouponValidDays) + " días después del último envío, más " +
		strconv.Itoa(mailcampaign.CouponSlackDays) + " de margen por si el envío se atrasa"
	if c.CouponEnd != nil {
		end = "vale hasta el " + c.CouponEnd.Format("02/01/2006")
	}
	return strings.Join(parts, "; ") + ". Un mismo código para toda la mitad, sin límite de usos; " + end + "; no se suma a otras promociones"
}

func campaignPathFor(s Subject) string {
	if s == SubjectCampaignStop {
		return PathCampaignStop
	}
	return PathCampaignApprove
}

var (
	campaignTmpl = mustTemplate(`{{template "head" .Title}}
<h1>{{.Title}}</h1>
{{with .Error}}<p class="err">{{.}}</p>{{end}}
<dl>{{range .Rows}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>{{end}}</dl>
{{range .Previews}}<h2>Versión {{.Label}}</h2>
<p class="note">Asunto: <strong>{{.Subject}}</strong> (así le llega a una clienta de ejemplo; cada persona ve su nombre)</p>
<div style="border:1px solid #8886;border-radius:.5rem;overflow:hidden;margin:.5rem 0 1rem">{{.Body}}</div>
{{end}}
{{if and .Open .Test (not .Test.Ready)}}<h2>Prueba obligatoria</h2>
{{if .Test.Outdated}}<p class="err">La campaña cambió desde la prueba del {{.Test.SentAt}} (por ejemplo, un producto cambió de precio, de foto o de stock). Pedile a Duet otra prueba con send_test_mail antes de aprobar.</p>
{{else}}<p class="err">Antes de aprobar, la campaña tiene que llegarte a tu mail: pedile a Duet que mande la prueba con send_test_mail y volvé a abrir este link.</p>{{end}}
{{else if .Open}}<form method="post" action="{{.Action}}">
<input type="hidden" name="t" value="{{.Token}}">
{{with .Test}}<h2>Prueba obligatoria</h2>
<p><label><input type="checkbox" name="prueba" value="{{.Fingerprint}}" required> Recibí en mi mail la prueba del {{.SentAt}}, la abrí y está bien.</label></p>{{end}}
<label for="code">Código de Google Authenticator</label>
<input class="code" id="code" name="code" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" autocomplete="one-time-code" required autofocus>
<button type="submit">{{.Button}}</button></form>
<p class="note">{{.Note}} El link vence el {{.Expires}}.</p>
{{else}}<p>Esta campaña {{.StateText}}.</p>{{end}}
</body></html>`)

	campaignTestUnsubscribeTmpl = campaignUnsubscribeTmplFor(PathCampaignTestUnsubscribe)
	campaignUnsubscribeTmpl     = campaignUnsubscribeTmplFor(PathCampaignUnsubscribe)
)

// campaignUnsubscribeTmplFor es la página de baja; la prueba usa la misma
// con otra acción, así se ve igual que la real.
func campaignUnsubscribeTmplFor(action string) *template.Template {
	return mustTemplate(`{{template "head" "Darse de baja"}}
<h1>Darse de baja</h1>
<p>Si confirmás, Más Hats no te va a mandar más mails.</p>
<form method="post" action="` + action + `">
<input type="hidden" name="t" value="{{.}}">
<button type="submit">Confirmar la baja</button></form>
</body></html>`)
}
