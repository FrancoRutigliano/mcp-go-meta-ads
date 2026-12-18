package ports

import (
	"context"

	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
)

// MailQuotaStore guarda la configuración de los cupos de mails y cuenta lo
// usado (DECISIONES.md #65). Cada tipo de mail pide lugar al tomar el mail,
// en la misma transacción (ver ClaimRecoveryEmail, ClaimPurchaseMail,
// ClaimCampaignRecipient y ReserveCampaignTest).
type MailQuotaStore interface {
	// MailQuotaSettings es la configuración que vale; false si no hay.
	MailQuotaSettings(ctx context.Context) (mailquota.Settings, bool, error)
	// SaveMailQuotaSettings guarda una configuración nueva, que pasa a valer.
	SaveMailQuotaSettings(ctx context.Context, s mailquota.Settings) (mailquota.Settings, error)
	// SeedMailQuotaSettings guarda s sólo si nunca hubo configuración y
	// devuelve la que vale.
	SeedMailQuotaSettings(ctx context.Context, s mailquota.Settings) (mailquota.Settings, error)
	// MailQuotaUsage son los mails de cada tipo del día y del mes de w.
	MailQuotaUsage(ctx context.Context, w mailquota.Window) (mailquota.Usage, error)
}
