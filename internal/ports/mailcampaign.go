package ports

import (
	"context"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
)

// MailCampaignStore guarda las campañas de mail y su grupo (DECISIONES.md #62).
type MailCampaignStore interface {
	CreateMailCampaign(ctx context.Context, c mailcampaign.Campaign) (mailcampaign.Campaign, error)
	GetMailCampaign(ctx context.Context, id int64) (mailcampaign.Campaign, error)
	// ListMailCampaigns son las últimas limit campañas, de la más nueva a la más vieja.
	ListMailCampaigns(ctx context.Context, limit int) ([]mailcampaign.Campaign, error)
	// SendingMailCampaigns son las aprobadas que siguen saliendo.
	SendingMailCampaigns(ctx context.Context) ([]mailcampaign.Campaign, error)

	// CampaignAudience es el grupo hoy: clientes de la copia que aceptan
	// novedades, con mail, sin baja y sin otra campaña desde mailedSince.
	CampaignAudience(ctx context.Context, s mailcampaign.Segment, mailedSince, now time.Time) ([]mailcampaign.Recipient, error)
	// StartMailCampaign pasa c de pendiente a "sending" y guarda su grupo,
	// todo junto. registry.ErrConflict si ya no estaba pendiente.
	StartMailCampaign(ctx context.Context, c mailcampaign.Campaign, rs []mailcampaign.Recipient) error
	// StopMailCampaign frena c (que tiene que seguir "sending") y deja sin
	// salir a los que esperaban. registry.ErrConflict si ya no salía.
	StopMailCampaign(ctx context.Context, c mailcampaign.Campaign) error
	// FinishMailCampaign la marca terminada si ya no queda nadie esperando.
	FinishMailCampaign(ctx context.Context, id int64) (bool, error)

	// ClaimCampaignRecipient toma la próxima persona que espera en la mitad y
	// la pasa a "sending", si la campaña sigue saliendo y no se pasa el cupo
	// de la mitad ni el tope diario. false si no hay a quién o no hay lugar.
	// Cuenta y toma de a uno por vez aunque haya dos servidores andando.
	ClaimCampaignRecipient(ctx context.Context, c mailcampaign.Claim) (mailcampaign.Recipient, bool, error)
	// UpdateCampaignRecipient guarda el estado nuevo sólo si sigue "sending".
	UpdateCampaignRecipient(ctx context.Context, r mailcampaign.Recipient) error
	// ReleaseCampaignRecipient devuelve a la fila a quien seguro no recibió el mail.
	ReleaseCampaignRecipient(ctx context.Context, id int64) error
	// MarkStuckCampaignRecipients pasa a "uncertain" los "sending" tomados antes de before.
	MarkStuckCampaignRecipients(ctx context.Context, before time.Time) (int, error)
	GetCampaignRecipient(ctx context.Context, id int64) (mailcampaign.Recipient, error)

	// CountCampaignAttemptsSince son los mails de campaña tomados desde since
	// (también los rechazados; no los omitidos).
	CountCampaignAttemptsSince(ctx context.Context, since time.Time) (int, error)
	// CountVersionAttemptsSince son los de una mitad tomados desde since.
	CountVersionAttemptsSince(ctx context.Context, campaignID int64, label string, since time.Time) (int, error)
	// CampaignHealth son los enviados, rebotados y con queja de la campaña.
	CampaignHealth(ctx context.Context, id int64) (mailcampaign.Health, error)
	// CampaignStats son los números de cada mitad, con lo que avisó Resend.
	CampaignStats(ctx context.Context, id int64) ([]mailcampaign.VersionStats, error)
	// CampaignSent son las personas a las que ya les salió el mail.
	CampaignSent(ctx context.Context, id int64) ([]mailcampaign.Recipient, error)

	// ReserveCampaignTest guarda la prueba como "sending" si sus mails
	// entran en el tope del día (mails de campaña y otras pruebas desde
	// since). false si no entran. Usa el mismo bloqueo que
	// ClaimCampaignRecipient, así no se pasan aunque corran juntos.
	ReserveCampaignTest(ctx context.Context, t mailcampaign.TestMail, since time.Time, dailyCap int) (mailcampaign.TestMail, bool, error)
	// FinishCampaignTest guarda cómo terminó la prueba, sólo si seguía "sending".
	FinishCampaignTest(ctx context.Context, t mailcampaign.TestMail) error
	// LatestCampaignTest es la última prueba de la campaña que salió entera.
	LatestCampaignTest(ctx context.Context, campaignID int64) (mailcampaign.TestMail, bool, error)
}
