package mcp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/customer"
)

// webhookPrefix es donde Tiendanube manda los webhooks de privacidad.
const webhookPrefix = "/webhooks/tiendanube/"

// maxWebhookBody acota lo que se lee de un webhook.
const maxWebhookBody = 64 << 10

// signatureHeader es la firma de Tiendanube: HMAC-SHA256 del cuerpo con la
// clave secreta de la app.
const signatureHeader = "X-Linkedstore-Hmac-Sha256"

const (
	topicStoreRedact    = "store-redact"
	topicCustomerRedact = "customers-redact"
	topicDataRequest    = "customers-data-request"
)

var privacyTopics = map[string]bool{topicStoreRedact: true, topicCustomerRedact: true, topicDataRequest: true}

// Redactor borra los datos que pide Tiendanube (DECISIONES.md #61).
type Redactor interface {
	Redact(ctx context.Context, r customer.Redaction) error
	RedactStore(ctx context.Context) error
}

// StorePrivacy hace que los webhooks de privacidad borren de verdad: hace
// falta la clave secreta de la app para comprobar que el aviso es de
// Tiendanube, y el id de la tienda para no borrar por avisos de otra.
type StorePrivacy struct {
	Secret   string // secreto — no debe loguearse jamás
	StoreID  string
	Redactor Redactor
}

// tiendanubeWebhooks responde los webhooks de privacidad que Tiendanube exige.
// Sin StorePrivacy no hay copia de clientes (DECISIONES.md #31): se confirma la
// recepción y se descarta el cuerpo. Con StorePrivacy, el aviso tiene que
// venir firmado y se borra lo que pide (DECISIONES.md #61).
func tiendanubeWebhooks(p *StorePrivacy) http.Handler {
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
		if p == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, maxWebhookBody))
			slog.Info("webhook de privacidad de Tiendanube recibido; no hay datos de clientes guardados", "topic", topic)
			w.WriteHeader(http.StatusOK)
			return
		}
		p.handle(w, r, topic)
	})
}

// privacyPayload es lo que manda Tiendanube; el mail sólo se usa para
// encontrar los mails que le mandamos a esa persona.
type privacyPayload struct {
	StoreID  flexID `json:"store_id"`
	Customer *struct {
		ID    flexID `json:"id"`
		Email string `json:"email"`
	} `json:"customer"`
	OrdersToRedact []flexID `json:"orders_to_redact"`
	DataRequest    *struct {
		ID flexID `json:"id"`
	} `json:"data_request"`
}

func (p *StorePrivacy) handle(w http.ResponseWriter, r *http.Request, topic string) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBody+1))
	if err != nil || len(body) > maxWebhookBody {
		http.Error(w, "cuerpo ilegible o demasiado grande", http.StatusBadRequest)
		return
	}
	if !validSignature(p.Secret, body, r.Header.Get(signatureHeader)) {
		slog.Warn("webhook de privacidad de Tiendanube con firma inválida o sin firma; no se borra nada",
			"topic", topic, "trae_firma", r.Header.Get(signatureHeader) != "")
		http.Error(w, "firma inválida", http.StatusUnauthorized)
		return
	}
	var payload privacyPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}
	if strconv.FormatInt(int64(payload.StoreID), 10) != p.StoreID {
		slog.Warn("webhook de privacidad de otra tienda; se ignora", "topic", topic)
		w.WriteHeader(http.StatusOK)
		return
	}
	err = p.apply(r.Context(), topic, payload)
	if domain.KindOf(err) == domain.KindInvalidInput {
		// Reintentar no lo arregla: se avisa en el log y se confirma.
		slog.Warn("webhook de privacidad de Tiendanube sin los datos necesarios; no se borra nada", "topic", topic, "error", err)
		w.WriteHeader(http.StatusOK)
		return
	}
	if err != nil {
		// 500: Tiendanube reintenta durante 48 horas.
		slog.Error("webhook de privacidad de Tiendanube: no se pudo cumplir", "topic", topic, "error", err)
		http.Error(w, "no se pudo procesar", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (p *StorePrivacy) apply(ctx context.Context, topic string, payload privacyPayload) error {
	switch topic {
	case topicStoreRedact:
		if err := p.Redactor.RedactStore(ctx); err != nil {
			return err
		}
		slog.Warn("Tiendanube pidió borrar los datos de la tienda: se borró la copia de clientes y las direcciones de los mails")
	case topicCustomerRedact:
		red := customer.Redaction{}
		if payload.Customer != nil {
			red.CustomerID, red.Email = int64(payload.Customer.ID), payload.Customer.Email
		}
		for _, id := range payload.OrdersToRedact {
			red.OrderIDs = append(red.OrderIDs, int64(id))
		}
		if err := p.Redactor.Redact(ctx, red); err != nil {
			return err
		}
		slog.Info("Tiendanube pidió borrar los datos de un cliente: borrado", "pedidos", len(red.OrderIDs))
	case topicDataRequest:
		// Tiendanube pide que la app le entregue los datos a la tienda, que
		// es Franco: queda en el log con el id (sin nombre ni mail) para que
		// los pida (DECISIONES.md #61).
		var customerID, requestID int64
		if payload.Customer != nil {
			customerID = int64(payload.Customer.ID)
		}
		if payload.DataRequest != nil {
			requestID = int64(payload.DataRequest.ID)
		}
		slog.Warn("Tiendanube pidió los datos guardados de un cliente: hay que entregárselos a la tienda",
			"cliente", customerID, "pedido_de_datos", requestID)
	}
	return nil
}

// validSignature compara la firma en tiempo constante. Tiendanube la manda
// en hexadecimal; se acepta también base64 del mismo HMAC, que igual exige
// la clave.
func validSignature(secret string, body []byte, header string) bool {
	header = strings.TrimSpace(header)
	if secret == "" || header == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	want := mac.Sum(nil)
	if got, err := hex.DecodeString(header); err == nil && hmac.Equal(got, want) {
		return true
	}
	got, err := base64.StdEncoding.DecodeString(header)
	return err == nil && hmac.Equal(got, want)
}

// flexID acepta un id como número o como texto.
type flexID int64

func (f *flexID) UnmarshalJSON(b []byte) error {
	b = bytes.Trim(bytes.TrimSpace(b), `"`)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		*f = 0
		return nil
	}
	n, err := strconv.ParseInt(string(b), 10, 64)
	if err != nil {
		return err
	}
	*f = flexID(n)
	return nil
}
