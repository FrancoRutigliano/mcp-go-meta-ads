package domain

import "time"

// AccountStatus es account_status de la cuenta publicitaria.
type AccountStatus int

const (
	AccountActive            AccountStatus = 1
	AccountDisabled          AccountStatus = 2
	AccountUnsettled         AccountStatus = 3 // deuda sin pagar
	AccountPendingRiskReview AccountStatus = 7
	AccountPendingSettlement AccountStatus = 8
	AccountInGracePeriod     AccountStatus = 9
	AccountPendingClosure    AccountStatus = 100
	AccountClosed            AccountStatus = 101
)

// IsActive indica si la cuenta puede publicar anuncios.
func (s AccountStatus) IsActive() bool { return s == AccountActive }

// AccountInfo es el estado de la cuenta publicitaria.
type AccountInfo struct {
	Name          string
	Status        AccountStatus
	DisableReason int // 0 = sin motivo de bloqueo
	// SpendCap es el límite de gasto total; nil = la cuenta no tiene límite.
	SpendCap    *Money
	AmountSpent Money // gastado contra ese límite
	Currency    string
}

// SpendCapUsage devuelve la fracción del límite de gasto ya usada (0,63 = 63%),
// o nil si la cuenta no tiene límite.
func (a AccountInfo) SpendCapUsage() *float64 {
	if a.SpendCap == nil || a.SpendCap.Cents <= 0 {
		return nil
	}
	v := float64(a.AmountSpent.Cents) / float64(a.SpendCap.Cents)
	return &v
}

// AdIssue es un anuncio que Meta frenó o marcó con problemas.
type AdIssue struct {
	AdID       string
	AdName     string
	CampaignID string
	Status     string // WITH_ISSUES o DISAPPROVED
	Summary    string // resumen de Meta; vacío si no lo dio
	Message    string // explicación de Meta
}

// Activity es un cambio registrado en la cuenta (quién hizo qué y cuándo).
type Activity struct {
	Time        time.Time // cero si Meta la mandó ilegible
	Type        string    // event_type de Meta
	Description string    // descripción traducida por Meta
	ObjectName  string
	Actor       string
	OldValue    string
	NewValue    string
}
