package app

import (
	"sort"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// Severity ordena los hallazgos: un bloqueo frena la entrega por completo.
type Severity int

const (
	SeverityBlocker Severity = iota
	SeverityWarning
)

// FindingKind identifica qué se detectó; la presentación lo traduce.
type FindingKind int

const (
	FindingAccountInactive FindingKind = iota
	FindingAccountPayment              // pago pendiente o período de gracia: todavía publica
	FindingSpendCapReached
	FindingSpendCapNear
	FindingNoActiveCampaigns
	FindingAdIssue
	FindingLearningLimited
	FindingDeliveryRecommendation
)

// Finding es una traba detectada, con el dato que la explica.
type Finding struct {
	Kind     FindingKind
	Severity Severity

	Account        *domain.AccountInfo    // AccountInactive, AccountPayment, SpendCap*
	LastChange     *domain.Activity       // NoActiveCampaigns: último cambio de estado de campaña
	AdIssue        *domain.AdIssue        // AdIssue
	AdSets         []string               // LearningLimited: nombres de los conjuntos
	Recommendation *domain.Recommendation // DeliveryRecommendation
}

const (
	// spendCapWarnRatio es la fracción del límite de gasto desde la que se avisa.
	spendCapWarnRatio = 0.8
	// campaignStatusEvent es el event_type de Meta para un cambio de estado de campaña.
	campaignStatusEvent = "update_campaign_run_status"
	// deliveryErrorType es el tipo de recomendación de Meta que indica un error de entrega.
	deliveryErrorType = "DELIVERY_ERROR"
)

func accountFindings(acc domain.AccountInfo) []Finding {
	var out []Finding
	switch {
	case acc.Status.IsActive():
	case acc.Status == domain.AccountInGracePeriod || acc.Status == domain.AccountPendingSettlement:
		out = append(out, Finding{Kind: FindingAccountPayment, Severity: SeverityWarning, Account: &acc})
	default:
		out = append(out, Finding{Kind: FindingAccountInactive, Severity: SeverityBlocker, Account: &acc})
	}
	usage := acc.SpendCapUsage()
	switch {
	case usage == nil:
	case *usage >= 1:
		out = append(out, Finding{Kind: FindingSpendCapReached, Severity: SeverityBlocker, Account: &acc})
	case *usage >= spendCapWarnRatio:
		out = append(out, Finding{Kind: FindingSpendCapNear, Severity: SeverityWarning, Account: &acc})
	}
	return out
}

// deliveryFinding detecta que ninguna campaña está publicando, según el estado
// efectivo de Meta. Si no se pudieron leer (nil), no se afirma nada.
func deliveryFinding(active []domain.Campaign, acts []domain.Activity) []Finding {
	if active == nil || len(active) > 0 {
		return nil
	}
	return []Finding{{Kind: FindingNoActiveCampaigns, Severity: SeverityBlocker, LastChange: lastOfType(acts, campaignStatusEvent)}}
}

func lastOfType(acts []domain.Activity, eventType string) *domain.Activity {
	var last *domain.Activity
	for i := range acts {
		if acts[i].Type == eventType && (last == nil || acts[i].Time.After(last.Time)) {
			last = &acts[i]
		}
	}
	return last
}

func adIssueFindings(issues []domain.AdIssue) []Finding {
	out := make([]Finding, 0, len(issues))
	for i := range issues {
		out = append(out, Finding{Kind: FindingAdIssue, Severity: SeverityWarning, AdIssue: &issues[i]})
	}
	return out
}

// learningFinding junta los conjuntos activos con aprendizaje limitado: los
// pausados no gastan, así que no son una traba hoy.
func learningFinding(sets []domain.AdSet) []Finding {
	var names []string
	for _, s := range sets {
		if s.EffectiveStatus == "ACTIVE" && s.Learning.Status == domain.LearningLimited {
			names = append(names, s.Name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return []Finding{{Kind: FindingLearningLimited, Severity: SeverityWarning, AdSets: names}}
}

func deliveryRecommendationFindings(recs []domain.Recommendation) []Finding {
	var out []Finding
	for i := range recs {
		if recs[i].Type == deliveryErrorType {
			out = append(out, Finding{Kind: FindingDeliveryRecommendation, Severity: SeverityWarning, Recommendation: &recs[i]})
		}
	}
	return out
}

// sortFindings pone los bloqueos primero, respetando el orden de detección.
func sortFindings(fs []Finding) []Finding {
	out := append([]Finding(nil), fs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Severity < out[j].Severity })
	return out
}
