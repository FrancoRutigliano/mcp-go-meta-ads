package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

func proposeDuplicateTool() mcp.Tool {
	return mcp.NewTool("propose_duplicate",
		mcp.WithDescription("Paso 1 de 2 (SIN efecto): propone duplicar un anuncio ganador en otro conjunto (prueba otro público) o un conjunto ganador con sus anuncios (escala con otro presupuesto). La copia nace PAUSADA. Devuelve un proposal_id y los datos exactos de la recomendación a aprobar (type=duplicate). NO cambia nada en Meta; se aplica con confirm_action. Activar la copia es otra propuesta (propose_ad_status o propose_adset_status)."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithString("level", mcp.Required(), mcp.Enum("ad", "adset"),
			mcp.Description("ad: copiar un anuncio a otro conjunto. adset: copiar un conjunto con sus anuncios.")),
		mcp.WithString("source_id", mcp.Required(), mcp.Description("Id del anuncio o del conjunto a copiar.")),
		mcp.WithString("destination_id", mcp.Description("Con level=ad, el conjunto destino (obligatorio, distinto del actual). Con level=adset, la campaña destino; vacío = la misma campaña.")),
	)
}

func proposeDuplicateHandler(uc *app.ProposeDuplicate) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		level := domain.BudgetLevel(strings.TrimSpace(req.GetString("level", "")))
		p, err := uc.Execute(ctx, level, strings.TrimSpace(req.GetString("source_id", "")),
			strings.TrimSpace(req.GetString("destination_id", "")))
		if err != nil {
			slog.Error("propose_duplicate falló", "tool", "propose_duplicate", "kind", domain.KindOf(err), "error", err.Error())
			return mcp.NewToolResultError(messageForError(err)), nil
		}
		return mcp.NewToolResultText(formatDuplicateProposal(p)), nil
	}
}

func formatDuplicateProposal(p domain.Proposal) string {
	d := p.Duplicate
	var b strings.Builder
	b.WriteString("Propuesta lista (todavía no cambié nada):\n")
	variable := "budget"
	if d.Level == domain.LevelAd {
		variable = "audience"
		fmt.Fprintf(&b, "• Copiar el anuncio \"%s\" al conjunto \"%s\" (%s).\n", p.EntityName, d.DestName, d.DestID)
		b.WriteString("• Usa el mismo creativo y texto; lo que cambia es el público del conjunto destino.\n")
	} else {
		fmt.Fprintf(&b, "• Copiar el conjunto \"%s\" con sus %d anuncios a la campaña \"%s\" (%s).\n", p.EntityName, len(d.AdIDs), d.DestName, d.DestID)
		b.WriteString("• La copia tiene el mismo presupuesto y la misma segmentación, y empieza a aprender de cero.\n")
	}
	b.WriteString("• La copia nace pausada: no gasta hasta que se active con otra propuesta aprobada.\n")
	fmt.Fprintf(&b, "• La recomendación a aprobar tiene que ser: target_type=%s, target_id=%s, type=duplicate, variable_changed=%s, main_value=%s\n",
		d.Level, p.TargetID(), variable, d.DestID)
	fmt.Fprintf(&b, "• Para aplicarlo, confirmá con la tool confirm_action usando proposal_id=%s\n", p.ID)
	fmt.Fprintf(&b, "• La propuesta vence a las %s.", p.ExpiresAt.Format("15:04"))
	return b.String()
}

func formatDuplicateConfirmation(p domain.Proposal) string {
	what := "el anuncio"
	if p.Level == domain.LevelAdSet && p.Duplicate != nil {
		what = fmt.Sprintf("el conjunto (con sus %d anuncios)", len(p.Duplicate.AdIDs))
	}
	dest := p.After
	if p.Duplicate != nil {
		dest = nameOr(p.Duplicate.DestName, p.Duplicate.DestID)
	}
	return fmt.Sprintf("✅ Hecho. Copié %s \"%s\" en \"%s\". La copia tiene el id %s y quedó pausada: para que gaste hay que activarla con otra propuesta.",
		what, nameOr(p.EntityName, p.EntityID), dest, p.ResultID)
}
