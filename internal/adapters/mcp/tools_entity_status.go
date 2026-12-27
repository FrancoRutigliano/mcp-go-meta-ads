package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

func proposeAdSetStatusTool() mcp.Tool {
	return entityStatusTool("propose_adset_status", "adset_id",
		"Paso 1 de 2 (SIN efecto): propone pausar o activar un conjunto de anuncios y devuelve un proposal_id. NO cambia nada en Meta; para aplicarlo hay que confirmar con confirm_action y una recomendación aprobada. Activar reserva del tope diario el presupuesto diario del conjunto (o el de la campaña, si la plata está ahí).",
		"ID del conjunto de anuncios a pausar o activar.")
}

func proposeAdStatusTool() mcp.Tool {
	return entityStatusTool("propose_ad_status", "ad_id",
		"Paso 1 de 2 (SIN efecto): propone pausar o activar un anuncio y devuelve un proposal_id. NO cambia nada en Meta; para aplicarlo hay que confirmar con confirm_action y una recomendación aprobada. Activar reserva del tope diario el presupuesto diario de su conjunto o de su campaña. Después de pausar un anuncio, registralo con set_ad_state (paused).",
		"ID del anuncio a pausar o activar.")
}

func entityStatusTool(name, idParam, description, idDescription string) mcp.Tool {
	return mcp.NewTool(name,
		mcp.WithDescription(description),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithString(idParam, mcp.Required(), mcp.Description(idDescription)),
		mcp.WithString("action", mcp.Required(), mcp.Enum("pause", "activate"),
			mcp.Description("'pause' (pausar) o 'activate' (activar).")),
	)
}

func proposeAdSetStatusHandler(uc *app.ProposeEntityStatus) server.ToolHandlerFunc {
	return entityStatusHandler(uc, domain.ProposalAdSetStatus, "adset_id", "propose_adset_status")
}

func proposeAdStatusHandler(uc *app.ProposeEntityStatus) server.ToolHandlerFunc {
	return entityStatusHandler(uc, domain.ProposalAdStatus, "ad_id", "propose_ad_status")
}

func entityStatusHandler(uc *app.ProposeEntityStatus, kind domain.ProposalKind, idParam, tool string) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		p, err := uc.Execute(ctx, kind, req.GetString(idParam, ""), domain.CampaignAction(req.GetString("action", "")))
		if err != nil {
			return jsonFailES(tool, err), nil
		}
		return jsonProposal(p, statusDetail(p), formatEntityStatusProposal(p)), nil
	}
}

// formatEntityStatusProposal muestra qué se pausa o activa, dónde está y, si
// se activa, cuánto puede gastar por día.
func formatEntityStatusProposal(p domain.Proposal) string {
	var b strings.Builder
	b.WriteString("Propuesta lista (todavía no cambié nada):\n")
	fmt.Fprintf(&b, "• Acción: %s el %s \"%s\" (de la campaña \"%s\"), de %s a %s.\n",
		accionES(p.After), nivelES(p.Level), entityNameOf(p), nameOr(p.CampaignName, p.CampaignID),
		statusMascES(p.Before), statusMascES(p.After))
	if domain.CampaignStatus(p.After) == domain.CampaignActive {
		b.WriteString(activationLine(p))
	}
	fmt.Fprintf(&b, "• Para aplicarlo, confirmá con la tool confirm_action usando proposal_id=%s\n", p.ID)
	fmt.Fprintf(&b, "• La propuesta vence a las %s.", p.ExpiresAt.Format("15:04"))
	return b.String()
}

// countedOnce aclara que el presupuesto no se reserva dos veces el mismo día
// (DECISIONES.md #66).
const countedOnce = " (una sola vez por conjunto o campaña: si ya se reservó hoy, no suma)"

func activationLine(p domain.Proposal) string {
	if p.DailyCost == nil {
		return "• No se puede calcular cuánto gastaría por día (presupuesto total): confirm_action no lo va a activar.\n"
	}
	cost := formatMoney(*p.DailyCost)
	if !p.Active {
		return fmt.Sprintf("• Lo que está arriba está pausado: no gasta hasta activarlo, pero se reservan %s por día del tope%s.\n", cost, countedOnce)
	}
	return fmt.Sprintf("• Empieza a gastar apenas lo confirmes: se reservan %s por día del tope%s.\n", cost, countedOnce)
}

// formatEntityStatusConfirmation es el resultado de pausar o activar un
// conjunto o un anuncio.
func formatEntityStatusConfirmation(p domain.Proposal) string {
	out := fmt.Sprintf("✅ Hecho. El %s \"%s\" pasó de %s a %s.",
		nivelES(p.Level), entityNameOf(p), statusMascES(p.Before), statusMascES(p.After))
	if p.Kind == domain.ProposalAdStatus && domain.CampaignStatus(p.After) == domain.CampaignPaused {
		out += " Registralo en el ciclo con set_ad_state (state=paused)."
	}
	return out
}

func statusMascES(s string) string {
	switch domain.CampaignStatus(s) {
	case domain.CampaignActive:
		return "activo"
	case domain.CampaignPaused:
		return "pausado"
	default:
		return strings.ToLower(s)
	}
}
