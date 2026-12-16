package mcp

import (
	"fmt"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

const (
	// maxIssuesShown acota cuántos anuncios con problemas se listan uno por uno.
	maxIssuesShown = 10
	// maxNamesShown acota cuántos nombres de conjuntos se listan en un hallazgo.
	maxNamesShown = 10
)

// argentinaTZ es la hora de Buenos Aires (sin horario de verano).
var argentinaTZ = time.FixedZone("ART", -3*60*60)

// findingText explica un hallazgo en castellano.
func findingText(f app.Finding) string {
	switch f.Kind {
	case app.FindingAccountInactive:
		return fmt.Sprintf("La cuenta está %s%s: no puede publicar anuncios.",
			accountStatusES(f.Account.Status), disableReasonES(f.Account.DisableReason))
	case app.FindingAccountPayment:
		return fmt.Sprintf("La cuenta está %s: todavía publica, pero si el pago no se regulariza Meta la frena.",
			accountStatusES(f.Account.Status))
	case app.FindingSpendCapReached:
		return "Se alcanzó el límite de gasto de la cuenta: Meta frena todos los anuncios hasta que lo subas o lo quites."
	case app.FindingSpendCapNear:
		return "Estás cerca del límite de gasto de la cuenta: cuando se alcance, todos los anuncios se frenan sin aviso."
	case app.FindingNoActiveCampaigns:
		return noActiveText(f.LastChange)
	case app.FindingAdIssue:
		return adIssueText(*f.AdIssue)
	case app.FindingLearningLimited:
		return fmt.Sprintf("Aprendizaje limitado en %s: %s. Meta no junta suficientes resultados para optimizar; suele mejorar juntando conjuntos o subiendo el presupuesto.",
			plural(len(f.AdSets), "conjunto activo", "conjuntos activos"), namesList(f.AdSets))
	case app.FindingDeliveryRecommendation:
		return "Meta marca un error de entrega: " + f.Recommendation.Body
	default:
		return "Hallazgo sin descripción."
	}
}

func noActiveText(last *domain.Activity) string {
	text := "No hay ninguna campaña activa: la cuenta no está publicando anuncios."
	if last == nil || last.Time.IsZero() {
		return text
	}
	t := last.Time.In(argentinaTZ)
	text = fmt.Sprintf("%s El último cambio de estado de una campaña fue el %s a las %s («%s»",
		text, t.Format("02/01/2006"), t.Format("15:04"), last.ObjectName)
	if last.Actor != "" {
		text += ", por " + last.Actor
	}
	return text + ")."
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// namesList lista hasta maxNamesShown nombres y resume el resto.
func namesList(names []string) string {
	if len(names) <= maxNamesShown {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s y %d más", strings.Join(names[:maxNamesShown], ", "), len(names)-maxNamesShown)
}

func adIssueText(i domain.AdIssue) string {
	summary := i.Summary
	if strings.HasPrefix(strings.TrimSpace(i.Message), strings.TrimSpace(summary)) {
		summary = "" // Meta ya lo incluye al principio del mensaje
	}
	detail := strings.TrimSpace(strings.Join(nonEmpty(summary, i.Message), ". "))
	if detail == "" {
		detail = "Meta lo rechazó o lo frenó sin dar el motivo"
	}
	return fmt.Sprintf("Anuncio «%s» con problemas: %s", nameOr(i.AdName, i.AdID), detail)
}

func nonEmpty(parts ...string) []string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSuffix(strings.TrimSpace(p), "."); s != "" {
			out = append(out, s)
		}
	}
	if len(out) > 0 {
		out[len(out)-1] += "."
	}
	return out
}

func accountStatusES(s domain.AccountStatus) string {
	switch s {
	case domain.AccountDisabled:
		return "deshabilitada"
	case domain.AccountUnsettled:
		return "con una deuda sin pagar"
	case domain.AccountPendingRiskReview:
		return "en revisión de riesgo"
	case domain.AccountPendingSettlement:
		return "con un pago pendiente"
	case domain.AccountInGracePeriod:
		return "en período de gracia por un pago"
	case domain.AccountPendingClosure:
		return "en proceso de cierre"
	case domain.AccountClosed:
		return "cerrada"
	default:
		return fmt.Sprintf("inactiva (estado %d)", s)
	}
}

var disableReasons = map[int]string{
	1: "incumplimiento de las políticas de publicidad",
	2: "revisión de propiedad intelectual",
	3: "problema con el pago",
	6: "revisión de integridad del negocio",
	7: "cierre permanente",
	9: "falta de uso",
}

func disableReasonES(reason int) string {
	if reason == 0 {
		return ""
	}
	if es, ok := disableReasons[reason]; ok {
		return " por " + es
	}
	return fmt.Sprintf(" (motivo %d de Meta)", reason)
}
