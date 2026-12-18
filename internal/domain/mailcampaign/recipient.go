package mailcampaign

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"

	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
)

// RecipientStatus es el estado del mail de una persona.
type RecipientStatus string

const (
	// RecipientPending: espera su día y su hora.
	RecipientPending RecipientStatus = "pending"
	// RecipientSending: tomado por una pasada, saliendo.
	RecipientSending RecipientStatus = "sending"
	// RecipientSent: Resend lo aceptó.
	RecipientSent RecipientStatus = "sent"
	// RecipientUncertain: no se sabe si salió; cuenta como enviado.
	RecipientUncertain RecipientStatus = "uncertain"
	// RecipientSkipped: no sale (baja, campaña frenada, borrado de datos).
	RecipientSkipped RecipientStatus = "skipped"
	// RecipientFailed: no salió.
	RecipientFailed RecipientStatus = "failed"
)

// Recipient es una persona del grupo con su mitad.
type Recipient struct {
	ID         int64
	CampaignID int64
	CustomerID int64
	Email      string
	FirstName  string
	Version    string
	Status     RecipientStatus
	Detail     string
	ClaimedAt  *time.Time
	SentAt     *time.Time
	ProviderID string
}

// WithStatus devuelve la persona con otro estado y su motivo, sin mails a la vista.
func (r Recipient) WithStatus(s RecipientStatus, detail string) Recipient {
	r.Status, r.Detail = s, purchasemail.CleanDetail(detail)
	return r
}

// Split reparte el grupo en mitades al azar: perm es una permutación de
// 0..len(rs)-1 (rand.Perm). Las mitades quedan del mismo tamaño o con uno de diferencia.
func Split(rs []Recipient, labels []string, perm []int) []Recipient {
	out := make([]Recipient, len(rs))
	for i, p := range perm {
		r := rs[p]
		r.Version, r.Status = labels[i%len(labels)], RecipientPending
		out[i] = r
	}
	return out
}

// Personalize cambia {nombre} por el primer nombre. Sin nombre, saca el
// reemplazo con su coma y arranca con mayúscula: "{nombre}, tu sombrero"
// queda "Tu sombrero".
func Personalize(text, firstName string) string {
	if firstName != "" {
		return strings.ReplaceAll(text, NamePlaceholder, firstName)
	}
	for _, s := range []string{NamePlaceholder + ", ", ", " + NamePlaceholder, " " + NamePlaceholder, NamePlaceholder} {
		text = strings.ReplaceAll(text, s, "")
	}
	text = strings.TrimSpace(text)
	r, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}
	return string(unicode.ToUpper(r)) + text[size:]
}

// Health es cómo viene el envío: lo que sirve para el freno automático.
type Health struct {
	Sent       int
	Bounced    int
	Complained int
}

const (
	// minSentForBounce: con menos mails el porcentaje de rebote no dice nada.
	minSentForBounce = 20
	maxBouncePct     = 3
	// maxComplaintsPerThousand: más de una queja cada mil frena.
	maxComplaintsPerThousand = 1
)

// BrakeReason es el motivo para frenar solo el resto del grupo (plan de
// Duet del 17/12: rebote de más de 3 % o más de una queja cada mil), o "".
func (h Health) BrakeReason() string {
	switch {
	case h.Complained*1000 > h.Sent*maxComplaintsPerThousand:
		return "freno automático: hubo quejas de spam (más de 1 cada 1.000 mails)"
	case h.Sent >= minSentForBounce && h.Bounced*100 > h.Sent*maxBouncePct:
		return "freno automático: rebotó más del 3 % de los mails"
	}
	return ""
}

// VersionStats son los números de una mitad.
type VersionStats struct {
	Label        string
	Recipients   int
	Pending      int
	Sent         int // sent + uncertain
	Skipped      int
	Failed       int
	Delivered    int
	Opened       int
	Clicked      int
	Bounced      int
	Complained   int
	Unsubscribed int
}

// Claim pide la próxima persona de una mitad, sólo si no se pasa ni el cupo
// del día de esa mitad ni el cupo de mails de campaña (Gate, que también
// cuida lo reservado para los otros tipos de mail).
type Claim struct {
	CampaignID   int64
	Label        string
	At           time.Time // ahora: queda como claimed_at
	VersionQuota int
	Gate         mailquota.Gate // un mail de campaña; su día es desde cuándo se cuenta el cupo de la mitad
}
