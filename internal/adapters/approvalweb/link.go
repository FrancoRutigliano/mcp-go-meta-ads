// Package approvalweb es la página donde Franco aprueba con el código de 6
// dígitos (DECISIONES.md #35). El agente nunca ve ni manda el código: arma un
// link firmado con get_approval_link y Franco lo abre en el teléfono.
package approvalweb

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Subject es lo que autoriza un link.
type Subject string

const (
	// SubjectRecommendation aprueba una recomendación puntual.
	SubjectRecommendation Subject = "rec"
	// SubjectDailyCap fija el tope de gasto diario.
	SubjectDailyCap Subject = "cap"
	// SubjectRecoveryEmail aprueba un mail de recuperación de carrito.
	SubjectRecoveryEmail Subject = "mail"
	// SubjectUnsubscribe da de baja a quien recibió un mail de recuperación.
	SubjectUnsubscribe Subject = "baja"
	// SubjectCreativeDeletion aprueba borrar un archivo del bucket.
	SubjectCreativeDeletion Subject = "borrado"
	// SubjectRecoveryBatch aprueba varios mails de recuperación con un
	// código; el id es el corte (segundos Unix): entran los propuestos antes.
	SubjectRecoveryBatch Subject = "lote"
	// SubjectUpload abre la página para subir archivos al bucket.
	SubjectUpload Subject = "subir"
	// SubjectPurchaseTemplate activa la plantilla del mail post compra.
	SubjectPurchaseTemplate Subject = "compra"
	// SubjectPurchaseStop apaga el mail post compra.
	SubjectPurchaseStop Subject = "apagar-compra"
	// SubjectPurchaseUnsubscribe da de baja a quien recibió un mail post compra.
	SubjectPurchaseUnsubscribe Subject = "baja-compra"
	// SubjectCampaignApprove aprueba un mail de campaña.
	SubjectCampaignApprove Subject = "campana"
	// SubjectCampaignStop frena un mail de campaña que se está mandando.
	SubjectCampaignStop Subject = "frenar-campana"
	// SubjectCampaignUnsubscribe da de baja a quien recibió un mail de campaña.
	SubjectCampaignUnsubscribe Subject = "baja-campana"
	// SubjectCampaignTestUnsubscribe es el link de baja del mail de prueba:
	// muestra la misma página pero no da de baja a nadie.
	SubjectCampaignTestUnsubscribe Subject = "baja-prueba"
	// SubjectMailQuota abre la página para cambiar los cupos de mails.
	SubjectMailQuota Subject = "cupos"
)

const (
	minKeyBytes = 32
	// keyLabel separa la llave de los links de cualquier otro uso de la clave
	// del código: cambiarla invalida todos los links emitidos.
	keyLabel = "mashats/approval-link/v1"
)

var (
	// ErrLinkInvalid: el link no lo firmó este servidor o está mal armado.
	ErrLinkInvalid = errors.New("el link no es válido")
	// ErrLinkExpired: el link venció; hay que pedir uno nuevo.
	ErrLinkExpired = errors.New("el link venció")
)

// Link es lo que trae un token verificado.
type Link struct {
	Subject   Subject
	ID        int64 // id de la recomendación o del mail; 0 para el tope
	ExpiresAt time.Time
}

// Signer firma y verifica links con HMAC-SHA256.
type Signer struct {
	key []byte
	ttl time.Duration
	now func() time.Time
}

// NewSigner valida la llave y la vigencia.
func NewSigner(key []byte, ttl time.Duration, now func() time.Time) (*Signer, error) {
	if len(key) < minKeyBytes {
		return nil, fmt.Errorf("approvalweb: la llave tiene que tener al menos %d bytes", minKeyBytes)
	}
	if ttl <= 0 {
		return nil, errors.New("approvalweb: la vigencia del link tiene que ser positiva")
	}
	return &Signer{key: append([]byte(nil), key...), ttl: ttl, now: now}, nil
}

// DeriveKey saca la llave de los links de la clave del código de 6 dígitos,
// así no hace falta otra variable de entorno. HMAC es de un solo sentido:
// quien vea la llave no puede calcular códigos.
func DeriveKey(totpSecret string) []byte {
	mac := hmac.New(sha256.New, []byte(totpSecret))
	mac.Write([]byte(keyLabel))
	return mac.Sum(nil)
}

// Sign arma el token de un link y devuelve cuándo vence.
func (s *Signer) Sign(subject Subject, id int64) (string, time.Time) {
	return s.SignFor(subject, id, s.ttl)
}

// SignFor es Sign con otra vigencia (el link de baja dura mucho más).
func (s *Signer) SignFor(subject Subject, id int64, ttl time.Duration) (string, time.Time) {
	expires := s.now().Add(ttl).Truncate(time.Second)
	payload := fmt.Sprintf("%s.%d.%d", subject, id, expires.Unix())
	return s.signPayload(payload), expires
}

// Verify comprueba la firma, el formato y la vigencia.
func (s *Signer) Verify(token string) (Link, error) {
	encPayload, encSig, ok := strings.Cut(token, ".")
	if !ok {
		return Link{}, ErrLinkInvalid
	}
	sig, err := decode(encSig)
	if err != nil || !hmac.Equal(sig, s.mac(encPayload)) {
		return Link{}, ErrLinkInvalid
	}
	payload, err := decode(encPayload)
	if err != nil {
		return Link{}, ErrLinkInvalid
	}
	link, err := parsePayload(string(payload))
	if err != nil {
		return Link{}, err
	}
	if !s.now().Before(link.ExpiresAt) {
		return Link{}, ErrLinkExpired
	}
	return link, nil
}

func (s *Signer) signPayload(payload string) string {
	enc := encode([]byte(payload))
	return enc + "." + encode(s.mac(enc))
}

func (s *Signer) mac(encPayload string) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(encPayload))
	return m.Sum(nil)
}

func parsePayload(p string) (Link, error) {
	parts := strings.Split(p, ".")
	if len(parts) != 3 {
		return Link{}, ErrLinkInvalid
	}
	subject := Subject(parts[0])
	id, errID := strconv.ParseInt(parts[1], 10, 64)
	exp, errExp := strconv.ParseInt(parts[2], 10, 64)
	if errID != nil || errExp != nil || !validSubjectID(subject, id) {
		return Link{}, ErrLinkInvalid
	}
	return Link{Subject: subject, ID: id, ExpiresAt: time.Unix(exp, 0).UTC()}, nil
}

func validSubjectID(s Subject, id int64) bool {
	switch s {
	case SubjectRecommendation, SubjectRecoveryEmail, SubjectUnsubscribe, SubjectCreativeDeletion, SubjectRecoveryBatch,
		SubjectPurchaseTemplate, SubjectPurchaseStop, SubjectPurchaseUnsubscribe,
		SubjectCampaignApprove, SubjectCampaignStop, SubjectCampaignUnsubscribe, SubjectCampaignTestUnsubscribe:
		return id > 0
	case SubjectDailyCap, SubjectUpload, SubjectMailQuota:
		return id == 0
	default:
		return false
	}
}

func encode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// decode es estricto: rechaza saltos de línea y bits sobrantes.
func decode(s string) ([]byte, error) {
	if strings.ContainsAny(s, "\r\n") {
		return nil, ErrLinkInvalid
	}
	return base64.RawURLEncoding.Strict().DecodeString(s)
}
