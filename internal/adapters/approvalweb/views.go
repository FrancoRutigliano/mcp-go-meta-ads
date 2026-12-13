package approvalweb

import (
	"bytes"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// argentina es la zona en la que se muestran las fechas. Si el sistema no
// trae la base de zonas, se usa UTC-3 fijo (Argentina no tiene horario de
// verano).
var argentina = func() *time.Location {
	if loc, err := time.LoadLocation("America/Argentina/Buenos_Aires"); err == nil {
		return loc
	}
	return time.FixedZone("ART", -3*60*60)
}()

type row struct{ Label, Value string }

type recPage struct {
	IDText    string
	Rows      []row
	Pending   bool
	StateText string
	Token     string
	Expires   string
	Error     string
}

func recView(r registry.Recommendation, token string, link Link) recPage {
	rows := []row{
		{"Qué cambia", labelOr(typeLabels, r.Type, string(r.Type))},
		{labelOr(targetLabels, r.TargetType, string(r.TargetType)), r.TargetID},
	}
	if v := mainValueLabel(r); v != "" {
		rows = append(rows, row{"Valor nuevo", v})
	}
	if r.CostEstimate != nil {
		rows = append(rows, row{"Gasto estimado", pesosLabel(*r.CostEstimate)})
	}
	rows = append(rows,
		row{"Por qué", r.Hypothesis},
		row{"Qué se espera", r.ExpectedEffect},
		row{"Propuesta el", r.CreatedAt.In(argentina).Format("02/01 15:04")},
	)
	return recPage{
		IDText:    strconv.FormatInt(r.ID, 10),
		Rows:      rows,
		Pending:   r.Status == registry.StatusProposed,
		StateText: labelOr(statusLabels, r.Status, string(r.Status)),
		Token:     token,
		Expires:   link.ExpiresAt.In(argentina).Format("02/01 15:04"),
	}
}

type capPage struct {
	Rows    []row
	Token   string
	Expires string
	Amount  string
	Error   string
}

func capView(g registry.SpendGuard, token string, link Link) capPage {
	current := "sin tope (no se ejecuta nada que gaste)"
	if g.DailyCap.Cents > 0 {
		current = pesosLabel(g.DailyCap)
	}
	rows := []row{{"Tope actual", current}, {"Gastado hoy", pesosLabel(g.SpentToday)}}
	if g.BrakeTriggered {
		rows = append(rows, row{"Freno de emergencia", "activo: " + g.BrakeReason})
	}
	return capPage{Rows: rows, Token: token, Expires: link.ExpiresAt.In(argentina).Format("02/01 15:04")}
}

type doneView struct{ Title, Message string }

const layout = `{{define "head"}}<!doctype html><html lang="es"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><meta name="robots" content="noindex">
<title>{{.}} · Más Hats</title><style>
:root{color-scheme:light dark;font-family:system-ui,-apple-system,sans-serif}
body{max-width:28rem;margin:0 auto;padding:1.5rem 1rem;line-height:1.45}
h1{font-size:1.35rem;margin:0 0 1rem}
dl{display:grid;grid-template-columns:auto 1fr;gap:.4rem .9rem;margin:0 0 1.25rem}
dt{opacity:.7}dd{margin:0;overflow-wrap:anywhere}
label{display:block;font-weight:600;margin:.9rem 0 .35rem}
input{font-size:1.4rem;width:100%;box-sizing:border-box;padding:.55rem .7rem;border-radius:.5rem;border:1px solid #8888}
input.code{letter-spacing:.35em;text-align:center}
button{margin-top:1.1rem;width:100%;font-size:1.1rem;padding:.8rem;border:0;border-radius:.6rem;background:#1f6f43;color:#fff}
.err{background:#b3261e22;border-left:4px solid #b3261e;padding:.6rem .8rem;margin:0 0 1rem}
.note{opacity:.7;font-size:.9rem}
</style></head><body>{{end}}`

var (
	approveTmpl = mustTemplate(`{{template "head" (printf "Aprobar #%s" .IDText)}}
<h1>Recomendación #{{.IDText}}</h1>
{{with .Error}}<p class="err">{{.}}</p>{{end}}
<dl>{{range .Rows}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>{{end}}</dl>
{{if .Pending}}<form method="post" action="` + PathApprove + `">
<input type="hidden" name="t" value="{{.Token}}">
<label for="code">Código de Google Authenticator</label>
<input class="code" id="code" name="code" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" autocomplete="one-time-code" required autofocus>
<button type="submit">Aprobar</button></form>
<p class="note">Aprobar autoriza una sola ejecución. El link vence el {{.Expires}}.</p>
{{else}}<p>Esta recomendación {{.StateText}}.</p>{{end}}
</body></html>`)

	capTmpl = mustTemplate(`{{template "head" "Tope diario"}}
<h1>Tope de gasto diario</h1>
{{with .Error}}<p class="err">{{.}}</p>{{end}}
<dl>{{range .Rows}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>{{end}}</dl>
<form method="post" action="` + PathDailyCap + `">
<input type="hidden" name="t" value="{{.Token}}">
<label for="amount">Tope nuevo, en pesos</label>
<input id="amount" name="amount" inputmode="decimal" placeholder="6.000" value="{{.Amount}}" required autofocus>
<label for="code">Código de Google Authenticator</label>
<input class="code" id="code" name="code" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" autocomplete="one-time-code" required>
<button type="submit">Fijar tope</button></form>
<p class="note">Rige desde hoy. El link vence el {{.Expires}}.</p>
</body></html>`)

	doneTmpl = mustTemplate(`{{template "head" .Title}}<h1>{{.Title}}</h1><p>{{.Message}}</p><p class="note">Ya podés cerrar esta página.</p></body></html>`)

	errorTmpl = mustTemplate(`{{template "head" "Aviso"}}<h1>No se puede seguir</h1><p>{{.}}</p></body></html>`)
)

func mustTemplate(body string) *template.Template {
	return template.Must(template.Must(template.New("head").Parse(layout)).New("page").Parse(body))
}

// render escribe la página entera o, si la plantilla falla, un error simple:
// nunca una página a medias.
func render(w http.ResponseWriter, status int, t *template.Template, data any) {
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "page", data); err != nil {
		slog.Error("página de aprobación: no se pudo armar la página", "error", err)
		http.Error(w, "Algo falló de nuestro lado.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func renderError(w http.ResponseWriter, status int, message string) {
	render(w, status, errorTmpl, message)
}
