package approvalweb

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/app/mailquotaapp"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
)

// PathMailQuota es la página donde Franco cambia los cupos de mails con su
// código (DECISIONES.md #65). Vale desde el próximo mail, sin redeploy.
const PathMailQuota = "/cupos"

// MailQuota son los casos de uso de los cupos (lo implementa
// *mailquotaapp.Service).
type MailQuota interface {
	Status(ctx context.Context) (mailquotaapp.Status, error)
	Update(ctx context.Context, next mailquota.Settings, proof string) (mailquota.Settings, error)
}

// kindLabels es cómo se llama cada tipo de mail en la página.
var kindLabels = map[mailquota.Kind]string{
	mailquota.KindRecovery: "Carritos abandonados",
	mailquota.KindPurchase: "Post compra",
	mailquota.KindCampaign: "Campañas",
	mailquota.KindTest:     "Pruebas (send_test_mail)",
}

// errQuotaNumber: un campo no es un número entero.
var errQuotaNumber = errors.New("cada cupo es un número entero de mails, sin decimales (ej. 1500 o 1.500)")

// WithMailQuota agrega la página de los cupos de mails.
func WithMailQuota(svc MailQuota) Option {
	return func(h *handler, mux *http.ServeMux) {
		h.quota = svc
		mux.HandleFunc(PathMailQuota, h.mailQuota)
	}
}

// quotaField es un campo del formulario con lo que muestra.
type quotaField struct {
	Name, Label, Value string
}

// quotaKindRow es un tipo de mail: su uso de hoy y sus dos campos.
type quotaKindRow struct {
	Label, Usage string
	Reserve, Cap quotaField
}

type quotaPage struct {
	Rows                  []row
	Plan                  []quotaField
	Kinds                 []quotaKindRow
	Token, Expires, Error string
}

func (h *handler) mailQuota(w http.ResponseWriter, r *http.Request) {
	token, ok := h.readToken(w, r)
	if !ok {
		return
	}
	link, ok := h.verify(w, token, SubjectMailQuota)
	if !ok {
		return
	}
	st, err := h.quota.Status(r.Context())
	if err != nil {
		h.log.Error("página de cupos: no se pudo leer", "error", err)
		renderError(w, http.StatusInternalServerError, "No se pudieron leer los cupos. Probá de nuevo en un rato.")
		return
	}
	view := quotaView(st, token, link)
	if r.Method == http.MethodGet {
		render(w, http.StatusOK, quotaTmpl, view)
		return
	}
	view = view.withTyped(r)
	next, err := quotaFromForm(r)
	if err != nil {
		view.Error = err.Error()
		render(w, http.StatusUnprocessableEntity, quotaTmpl, view)
		return
	}
	saved, err := h.quota.Update(r.Context(), next, strings.TrimSpace(r.PostForm.Get("code")))
	if err != nil {
		h.log.Warn("cupos rechazados en la página", "error", err)
		view.Error = userMessage(err)
		render(w, statusFor(err), quotaTmpl, view)
		return
	}
	h.log.Info("cupos de mails cambiados desde la página", "tope_total_dia", saved.DailyTotal, "plan_mes", saved.PlanMonthly,
		"campana", saved.Limits[mailquota.KindCampaign], "carrito", saved.Limits[mailquota.KindRecovery], "por", saved.SetBy)
	render(w, http.StatusOK, doneTmpl, doneView{Title: "Cupos guardados",
		Message: fmt.Sprintf("Valen desde el próximo mail: hasta %s por día entre todos, %s de campañas, con %s guardados para carritos.",
			mails(saved.DailyTotal), mails(saved.Limits[mailquota.KindCampaign].Cap), mails(saved.Limits[mailquota.KindRecovery].Reserve))})
}

func quotaView(st mailquotaapp.Status, token string, link Link) quotaPage {
	s, rep := st.Settings, st.Report
	month := mails(rep.MonthUsed) + " (el plan no tiene tope por mes)"
	if rep.MonthLimit > 0 {
		month = mails(rep.MonthUsed) + " de " + mails(rep.MonthLimit)
	}
	page := quotaPage{
		Rows: []row{{"Hoy, entre todos", mails(rep.DayUsed) + " de " + mails(rep.DayLimit)}, {"Este mes", month},
			{"Último cambio", s.SetBy + ", " + s.SetAt.In(argentina).Format("02/01 15:04")}},
		Plan: []quotaField{
			{"plan_monthly", "Mails por mes del plan de Resend (0 = sin tope)", strconv.Itoa(s.PlanMonthly)},
			{"plan_daily", "Mails por día del plan de Resend (0 = sin tope)", strconv.Itoa(s.PlanDaily)},
			{"daily_total", "Tope total por día, entre todos los tipos", strconv.Itoa(s.DailyTotal)},
		},
		Token:   token,
		Expires: link.ExpiresAt.In(argentina).Format("02/01 15:04"),
	}
	for _, k := range rep.Kinds {
		page.Kinds = append(page.Kinds, quotaKindRow{
			Label:   kindLabels[k.Kind],
			Usage:   fmt.Sprintf("Hoy: %s de %s, quedan %s", mails(k.Used), mails(k.Cap), mails(k.Free)),
			Reserve: quotaField{"reserve_" + string(k.Kind), "Guardados (nadie más los usa)", strconv.Itoa(k.Reserve)},
			Cap:     quotaField{"cap_" + string(k.Kind), "Tope por día", strconv.Itoa(k.Cap)},
		})
	}
	return page
}

// withTyped deja en el formulario lo que escribió Franco, así un error no
// le borra los cambios.
func (p quotaPage) withTyped(r *http.Request) quotaPage {
	typed := func(f quotaField) quotaField {
		f.Value = r.PostForm.Get(f.Name)
		return f
	}
	out := p
	out.Plan = make([]quotaField, len(p.Plan))
	for i, f := range p.Plan {
		out.Plan[i] = typed(f)
	}
	out.Kinds = make([]quotaKindRow, len(p.Kinds))
	for i, k := range p.Kinds {
		k.Reserve, k.Cap = typed(k.Reserve), typed(k.Cap)
		out.Kinds[i] = k
	}
	return out
}

// quotaFromForm arma la configuración nueva. Que cierre lo revisa el servicio.
func quotaFromForm(r *http.Request) (mailquota.Settings, error) {
	var (
		s   mailquota.Settings
		err error
	)
	if s.PlanMonthly, err = formMails(r, "plan_monthly"); err != nil {
		return s, err
	}
	if s.PlanDaily, err = formMails(r, "plan_daily"); err != nil {
		return s, err
	}
	if s.DailyTotal, err = formMails(r, "daily_total"); err != nil {
		return s, err
	}
	for _, k := range mailquota.Kinds() {
		var l mailquota.Limit
		if l.Reserve, err = formMails(r, "reserve_"+string(k)); err != nil {
			return s, err
		}
		if l.Cap, err = formMails(r, "cap_"+string(k)); err != nil {
			return s, err
		}
		s = s.WithLimit(k, l)
	}
	return s, nil
}

// mailsPattern es un entero sin separadores o con punto de miles bien puesto
// (1500 o 1.500): "1.5" no se lee como 15.
var mailsPattern = regexp.MustCompile(`^(\d+|\d{1,3}(\.\d{3})+)$`)

// formMails lee un número entero de mails; acepta el punto de miles.
func formMails(r *http.Request, name string) (int, error) {
	raw := strings.TrimSpace(r.PostForm.Get(name))
	if !mailsPattern.MatchString(raw) {
		return 0, errQuotaNumber
	}
	n, err := strconv.Atoi(strings.ReplaceAll(raw, ".", ""))
	if err != nil || n < 0 || n > mailquota.MaxMails {
		return 0, errQuotaNumber
	}
	return n, nil
}

// mails escribe un número con punto de miles (1.500).
func mails(n int) string {
	s := strconv.Itoa(n)
	if n < 0 {
		return s
	}
	var b strings.Builder
	for i, d := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(d)
	}
	return b.String()
}

var quotaTmpl = mustTemplate(`{{template "head" "Cupos de mails"}}
<h1>Cupos de mails</h1>
{{with .Error}}<p class="err">{{.}}</p>{{end}}
<dl>{{range .Rows}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>{{end}}</dl>
<form method="post" action="` + PathMailQuota + `">
<input type="hidden" name="t" value="{{.Token}}">
{{range .Plan}}<label for="{{.Name}}">{{.Label}}</label>
<input id="{{.Name}}" name="{{.Name}}" inputmode="numeric" value="{{.Value}}" required>
{{end}}{{range .Kinds}}<h2>{{.Label}}</h2><p class="note">{{.Usage}}</p>
<label for="{{.Reserve.Name}}">{{.Reserve.Label}}</label>
<input id="{{.Reserve.Name}}" name="{{.Reserve.Name}}" inputmode="numeric" value="{{.Reserve.Value}}" required>
<label for="{{.Cap.Name}}">{{.Cap.Label}}</label>
<input id="{{.Cap.Name}}" name="{{.Cap.Name}}" inputmode="numeric" value="{{.Cap.Value}}" required>
{{end}}<label for="code">Código de Google Authenticator</label>
<input class="code" id="code" name="code" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" autocomplete="one-time-code" required>
<button type="submit">Guardar cupos</button></form>
<p class="note">Lo guardado de un tipo no lo puede usar ningún otro: una campaña nunca gasta el lugar de los carritos. Lo que a una campaña no le entra un día sale al siguiente. Los cambios valen desde el próximo mail. El link vence el {{.Expires}}.</p>
</body></html>`)
