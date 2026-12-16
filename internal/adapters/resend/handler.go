package resend

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailevent"
)

// WebhookPath es donde Resend manda los avisos (DECISIONES.md #58). Es
// pública: la protege la firma.
const WebhookPath = "/webhooks/resend"

const (
	// maxWebhookBody acota lo que se lee de un aviso.
	maxWebhookBody = 256 << 10
	// webhookReadTimeout corta a quien manda el cuerpo muy despacio.
	webhookReadTimeout = 10 * time.Second
)

// EventRecorder guarda un aviso verificado.
type EventRecorder interface {
	Record(ctx context.Context, e mailevent.Event) error
}

// WebhookHandler recibe los avisos: verifica la firma, guarda los resultados
// de los mails y responde 200. Con un error de la base responde 500 para que
// Resend reintente; con un aviso inválido, 400.
func WebhookHandler(v *WebhookVerifier, rec EventRecorder, now func() time.Time) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := CheckHeaders(r.Header, now()); err != nil {
			slog.Debug("aviso de Resend rechazado", "motivo", err.Error())
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(webhookReadTimeout))
		body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBody+1))
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if len(body) > maxWebhookBody {
			http.Error(w, "too large", http.StatusRequestEntityTooLarge)
			return
		}
		if err := v.Verify(r.Header, body, now()); err != nil {
			slog.Debug("aviso de Resend rechazado", "motivo", err.Error())
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		e, err := ParseEvent(r.Header, body)
		switch {
		case errors.Is(err, ErrIgnoredEvent):
			w.WriteHeader(http.StatusOK)
			return
		case err != nil:
			slog.Warn("aviso de Resend inválido", "error", err.Error())
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if err := rec.Record(r.Context(), e); err != nil {
			if domain.KindOf(err) == domain.KindInvalidInput {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			slog.Error("no se pudo guardar el aviso de Resend", "tipo", e.Kind, "error", err.Error())
			http.Error(w, "retry", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}
