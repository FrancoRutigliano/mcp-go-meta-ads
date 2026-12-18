package approvalweb

import (
	"net/url"
	"strings"
	"time"
)

// Links arma las URL completas que Duet le pasa a Franco.
type Links struct {
	base   string
	signer *Signer
}

// NewLinks recibe la URL pública del servidor (PUBLIC_URL).
func NewLinks(publicURL string, signer *Signer) Links {
	return Links{base: strings.TrimSuffix(publicURL, "/"), signer: signer}
}

// Recommendation es el link para aprobar una recomendación.
func (l Links) Recommendation(id int64) (string, time.Time) {
	return l.build(PathApprove, SubjectRecommendation, id)
}

// DailyCap es el link para fijar el tope de gasto diario.
func (l Links) DailyCap() (string, time.Time) {
	return l.build(PathDailyCap, SubjectDailyCap, 0)
}

// RecoveryEmail es el link para aprobar un mail de recuperación de carrito.
func (l Links) RecoveryEmail(id int64) (string, time.Time) {
	return l.build(PathRecoveryEmail, SubjectRecoveryEmail, id)
}

// CreativeDeletion es el link para aprobar el borrado de un archivo del bucket.
func (l Links) CreativeDeletion(id int64) (string, time.Time) {
	return l.build(PathCreativeDeletion, SubjectCreativeDeletion, id)
}

// RecoveryBatch es el link para aprobar de una vez los mails de recuperación
// propuestos hasta cutoff.
func (l Links) RecoveryBatch(cutoff time.Time) (string, time.Time) {
	return l.build(PathRecoveryBatch, SubjectRecoveryBatch, cutoff.Unix())
}

// MailQuota es el link de la página para cambiar los cupos de mails.
func (l Links) MailQuota() (string, time.Time) {
	return l.build(PathMailQuota, SubjectMailQuota, 0)
}

// Upload es el link de la página para subir archivos al bucket.
func (l Links) Upload() (string, time.Time) {
	return l.build(PathUpload, SubjectUpload, 0)
}

// Unsubscribe es el link de baja que va en cada mail de recuperación.
func (l Links) Unsubscribe(emailID int64) string {
	token, _ := l.signer.SignFor(SubjectUnsubscribe, emailID, unsubscribeLinkTTL)
	return l.base + PathUnsubscribe + "?t=" + url.QueryEscape(token)
}

// PurchaseTemplate es el link para activar la plantilla del mail post compra.
func (l Links) PurchaseTemplate(id int64) (string, time.Time) {
	return l.build(PathPurchaseTemplate, SubjectPurchaseTemplate, id)
}

// PurchaseStop es el link para apagar el mail post compra (id de la plantilla activa).
func (l Links) PurchaseStop(id int64) (string, time.Time) {
	return l.build(PathPurchaseStop, SubjectPurchaseStop, id)
}

// PurchaseUnsubscribe es el link de baja que va en cada mail post compra.
func (l Links) PurchaseUnsubscribe(mailID int64) string {
	token, _ := l.signer.SignFor(SubjectPurchaseUnsubscribe, mailID, unsubscribeLinkTTL)
	return l.base + PathPurchaseUnsubscribe + "?t=" + url.QueryEscape(token)
}

// CampaignApprove es el link para aprobar un mail de campaña.
func (l Links) CampaignApprove(id int64) (string, time.Time) {
	return l.build(PathCampaignApprove, SubjectCampaignApprove, id)
}

// CampaignStop es el link para frenar un mail de campaña que se está mandando.
func (l Links) CampaignStop(id int64) (string, time.Time) {
	return l.build(PathCampaignStop, SubjectCampaignStop, id)
}

// CampaignUnsubscribe es el link de baja que va en cada mail de campaña.
func (l Links) CampaignUnsubscribe(recipientID int64) string {
	token, _ := l.signer.SignFor(SubjectCampaignUnsubscribe, recipientID, unsubscribeLinkTTL)
	return l.base + PathCampaignUnsubscribe + "?t=" + url.QueryEscape(token)
}

func (l Links) build(path string, s Subject, id int64) (string, time.Time) {
	token, expires := l.signer.Sign(s, id)
	return l.base + path + "?t=" + url.QueryEscape(token), expires
}

// CampaignTestUnsubscribe es el link de baja del mail de prueba de una
// campaña: se ve igual pero no da de baja a nadie.
func (l Links) CampaignTestUnsubscribe(testID int64) string {
	token, _ := l.signer.SignFor(SubjectCampaignTestUnsubscribe, testID, unsubscribeLinkTTL)
	return l.base + PathCampaignTestUnsubscribe + "?t=" + url.QueryEscape(token)
}
