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

// formatDiagnosis arma la respuesta de get_account_diagnosis: bloqueos primero,
// después lo que hay que revisar, el límite de gasto y los últimos cambios.
func formatDiagnosis(d app.AccountDiagnosis) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Diagnóstico de la cuenta %s:\n", nameOr(d.Account.Name, "publicitaria"))
	b.WriteString(campaignCountLine(d))
	b.WriteString(findingsSection(d.Findings))
	b.WriteString(spendCapLine(d.Account))
	b.WriteString(changesSection(d.RecentChanges))
	if len(d.Unavailable) > 0 {
		fmt.Fprintf(&b, "\nNo pude revisar: %s.", strings.Join(d.Unavailable, ", "))
	}
	return strings.TrimRight(b.String(), "\n")
}

func campaignCountLine(d app.AccountDiagnosis) string {
	switch {
	case d.ActiveCampaigns < 0:
		return ""
	case d.TotalCampaigns < 0:
		return fmt.Sprintf("Campañas publicando: %d.\n", d.ActiveCampaigns)
	case d.TotalTruncated:
		return fmt.Sprintf("Campañas publicando: %d de %d o más.\n", d.ActiveCampaigns, d.TotalCampaigns)
	default:
		return fmt.Sprintf("Campañas publicando: %d de %d.\n", d.ActiveCampaigns, d.TotalCampaigns)
	}
}

func findingsSection(fs []app.Finding) string {
	if len(fs) == 0 {
		return "\n✅ No encontré trabas de configuración.\n"
	}
	var blockers, warnings []string
	issues := 0
	for _, f := range fs {
		if f.Kind == app.FindingAdIssue {
			issues++
			if issues > maxIssuesShown {
				continue
			}
		}
		line := "• " + findingText(f)
		if f.Severity == app.SeverityBlocker {
			blockers = append(blockers, line)
		} else {
			warnings = append(warnings, line)
		}
	}
	if extra := issues - maxIssuesShown; extra > 0 {
		warnings = append(warnings, fmt.Sprintf("• y %d anuncios más con problemas", extra))
	}

	var b strings.Builder
	if len(blockers) > 0 {
		fmt.Fprintf(&b, "\n🔴 Bloqueos (frenan la entrega):\n%s\n", strings.Join(blockers, "\n"))
	}
	if len(warnings) > 0 {
		fmt.Fprintf(&b, "\n⚠️ Para revisar:\n%s\n", strings.Join(warnings, "\n"))
	}
	return b.String()
}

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

func spendCapLine(acc domain.AccountInfo) string {
	usage := acc.SpendCapUsage()
	if usage == nil {
		return "\nSin límite de gasto en la cuenta.\n"
	}
	return fmt.Sprintf("\nLímite de gasto: usaste %s de %s (%.0f%%).\n",
		formatMoney(acc.AmountSpent), formatMoney(*acc.SpendCap), *usage*100)
}

func changesSection(acts []domain.Activity) string {
	if len(acts) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\nÚltimos cambios en la cuenta (últimos %d días):\n", app.DiagnosisLookbackDays)
	for _, a := range acts {
		b.WriteString(activityLine(a))
	}
	return b.String()
}

func activityLine(a domain.Activity) string {
	when := "sin fecha"
	if !a.Time.IsZero() {
		when = a.Time.In(argentinaTZ).Format("02/01 15:04")
	}
	line := fmt.Sprintf("• %s — %s: %s", when, nameOr(a.Actor, "alguien"), a.Description)
	if a.ObjectName != "" {
		line += fmt.Sprintf(" «%s»", a.ObjectName)
	}
	if a.OldValue != "" || a.NewValue != "" {
		line += fmt.Sprintf(" (%s → %s)", nameOr(a.OldValue, "—"), nameOr(a.NewValue, "—"))
	}
	return line + "\n"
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
