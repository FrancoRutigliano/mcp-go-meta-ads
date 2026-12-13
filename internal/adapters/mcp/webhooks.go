package mcp

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
)

// webhookPrefix es donde Tiendanube manda los webhooks de privacidad.
const webhookPrefix = "/webhooks/tiendanube/"

// maxWebhookBody acota lo que se lee de un webhook.
const maxWebhookBody = 64 << 10

var privacyTopics = map[string]bool{"store-redact": true, "customers-redact": true, "customers-data-request": true}

// tiendanubeWebhooks responde los webhooks de privacidad que Tiendanube exige.
// El servidor no guarda datos personales de clientes, así que no hay nada que
// borrar ni entregar: se confirma la recepción y se deja constancia en el log.
// El cuerpo se descarta sin leerlo (DECISIONES.md #31).
func tiendanubeWebhooks() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		topic := strings.TrimPrefix(r.URL.Path, webhookPrefix)
		if !privacyTopics[topic] {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, maxWebhookBody))
		slog.Info("webhook de privacidad de Tiendanube recibido; no hay datos de clientes guardados", "topic", topic)
		w.WriteHeader(http.StatusOK)
	})
}
