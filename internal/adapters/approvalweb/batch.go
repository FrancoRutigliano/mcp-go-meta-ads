package approvalweb

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/recoveryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// PathRecoveryBatch es la página donde un solo código aprueba varios mails de
// recuperación (DECISIONES.md #54).
const PathRecoveryBatch = "/aprobar-lote"

var errBadBatchID = errors.New("la lista de mails llegó mal: recargá la página")

// RecoveryBatches es la aprobación por lote (lo implementa
// *recoveryapp.Service).
type RecoveryBatches interface {
	PendingBatch(ctx context.Context, cutoff time.Time) ([]recovery.Email, error)
	ApproveBatch(ctx context.Context, cutoff time.Time, ids []int64, proof string) ([]recoveryapp.BatchItem, error)
}

// WithRecoveryBatches agrega la aprobación por lote de los mails.
func WithRecoveryBatches(svc RecoveryBatches) Option {
	return func(h *handler, mux *http.ServeMux) {
		h.batches = svc
		mux.HandleFunc(PathRecoveryBatch, h.approveBatch)
	}
}

func (h *handler) approveBatch(w http.ResponseWriter, r *http.Request) {
	token, ok := h.readToken(w, r)
	if !ok {
		return
	}
	link, ok := h.verify(w, token, SubjectRecoveryBatch)
	if !ok {
		return
	}
	cutoff := time.Unix(link.ID, 0).UTC()
	pending, err := h.batches.PendingBatch(r.Context(), cutoff)
	if err != nil {
		h.failEmail(w, err)
		return
	}
	view := h.batchView(pending, token, link)
	if r.Method == http.MethodGet || len(pending) == 0 {
		render(w, http.StatusOK, batchTmpl, view)
		return
	}
	ids, err := parseIDs(r.PostForm["id"])
	if err != nil {
		view.Error = err.Error()
		render(w, http.StatusUnprocessableEntity, batchTmpl, view)
		return
	}
	items, err := h.batches.ApproveBatch(r.Context(), cutoff, ids, strings.TrimSpace(r.PostForm.Get("code")))
	if err != nil {
		h.log.Warn("lote de mails no aprobado", "corte", cutoff, "mails", len(ids), "error", err)
		view.Error = batchMessage(err)
		render(w, statusFor(err), batchTmpl, view)
		return
	}
	result := batchResult(items)
	h.log.Info("lote de mails aprobado", "corte", cutoff, "mails", len(items), "enviados", result.Sent)
	render(w, http.StatusOK, batchDoneTmpl, result)
}

func parseIDs(raw []string) ([]int64, error) {
	ids := make([]int64, 0, len(raw))
	for _, s := range raw {
		id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		if err != nil || id <= 0 {
			return nil, errBadBatchID
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func batchMessage(err error) string {
	for _, known := range []error{recoveryapp.ErrEmptyBatch, recoveryapp.ErrBatchTooLarge, recoveryapp.ErrNotInBatch, recovery.ErrDailyCapReached} {
		if errors.Is(err, known) {
			return err.Error()
		}
	}
	return userMessage(err)
}

type batchRow struct {
	IDText, To, Cart, Subject, ViewURL string
}

type batchPage struct {
	Rows    []batchRow
	Count   int
	Token   string
	Expires string
	Error   string
}

func (h *handler) batchView(pending []recovery.Email, token string, link Link) batchPage {
	rows := make([]batchRow, 0, len(pending))
	for _, e := range pending {
		// Cada mail tiene su link para ver el diseño entero antes de aprobar.
		mailToken, _ := h.signer.Sign(SubjectRecoveryEmail, e.ID)
		rows = append(rows, batchRow{
			IDText:  strconv.FormatInt(e.ID, 10),
			To:      strings.TrimSpace(e.ContactName + " <" + e.To + ">"),
			Cart:    pesosWord(domain.Money{Cents: e.CheckoutTotal}) + " · " + strings.Join(e.ProductNames(), ", "),
			Subject: e.Subject,
			ViewURL: PathRecoveryEmail + "?t=" + url.QueryEscape(mailToken),
		})
	}
	return batchPage{Rows: rows, Count: len(rows), Token: token, Expires: link.ExpiresAt.In(argentina).Format("02/01 15:04")}
}

type batchOutcome struct {
	To, State, Detail string
}

type batchDone struct {
	Items         []batchOutcome
	Sent, NotSent int
}

func batchResult(items []recoveryapp.BatchItem) batchDone {
	out := batchDone{Items: make([]batchOutcome, 0, len(items))}
	for _, it := range items {
		detail := it.Email.Detail
		if it.Err != "" {
			detail = strings.TrimSpace(detail + " " + it.Err)
		}
		if it.Email.Status == recovery.StatusSent {
			out.Sent++
		} else {
			out.NotSent++
		}
		out.Items = append(out.Items, batchOutcome{To: it.Email.To, State: emailStatusLabels[it.Email.Status], Detail: detail})
	}
	return out
}

var (
	batchTmpl = mustTemplate(`{{template "head" "Aprobar lote"}}
<h1>Mails de recuperación: aprobar en lote</h1>
{{with .Error}}<p class="err">{{.}}</p>{{end}}
{{if .Rows}}<form method="post" action="` + PathRecoveryBatch + `">
<input type="hidden" name="t" value="{{.Token}}">
<p>{{.Count}} mails esperan tu aprobación. Destildá los que no quieras mandar.</p>
{{range .Rows}}<label style="font-weight:400;display:flex;gap:.6rem;align-items:flex-start;border:1px solid #8884;border-radius:.5rem;padding:.6rem;margin:.5rem 0">
<input type="checkbox" name="id" value="{{.IDText}}" checked style="width:auto;margin-top:.3rem">
<span><b>{{.To}}</b><br>{{.Subject}}<br><span class="note">{{.Cart}}</span><br><a href="{{.ViewURL}}" target="_blank" rel="noopener">Ver el mail entero</a></span></label>
{{end}}<label for="code">Código de Google Authenticator</label>
<input class="code" id="code" name="code" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" autocomplete="one-time-code" required>
<button type="submit">Aprobar y mandar los tildados</button></form>
<p class="note">Un solo código manda todos los tildados. Antes de cada envío se vuelve a revisar el carrito y la baja. El link vence el {{.Expires}}.</p>
{{else}}<p>No hay mails esperando aprobación en este lote.</p>{{end}}
</body></html>`)

	batchDoneTmpl = mustTemplate(`{{template "head" "Lote aprobado"}}<h1>Lote aprobado</h1>
<p>{{.Sent}} enviado{{if ne .Sent 1}}s{{end}}, {{.NotSent}} sin mandar.</p>
<dl>{{range .Items}}<dt>{{.To}}</dt><dd>{{.State}}{{with .Detail}}: {{.}}{{end}}</dd>{{end}}</dl>
<p class="note">Ya podés cerrar esta página.</p></body></html>`)
)
