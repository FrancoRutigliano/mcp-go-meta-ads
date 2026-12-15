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

func proposeCopyChangeTool() mcp.Tool {
	return mcp.NewTool("propose_copy_change",
		mcp.WithDescription("Paso 1 de 2 (SIN efecto): propone cambiar el texto principal, el título o los dos de un anuncio. Se aplica con un creativo nuevo igual al actual (mismo video o imagen, link y botón); el creativo nuevo tiene un solo texto por campo: si el anuncio usaba variantes, las que no se cambian quedan con la primera. Meta revisa el anuncio de nuevo. Devuelve un proposal_id y los datos exactos de la recomendación a aprobar (type=copy_change, variable copy). NO cambia nada en Meta; se aplica con confirm_action. No sirve para anuncios hechos con una publicación de la página o de Instagram: ese texto es el de la publicación."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithString("ad_id", mcp.Required(), mcp.Description("Id del anuncio.")),
		mcp.WithString("primary_text", mcp.Description("Texto principal nuevo (hasta 2200 caracteres). Vacío = no se toca.")),
		mcp.WithString("headline", mcp.Description("Título nuevo (hasta 255 caracteres). Vacío = no se toca.")),
	)
}

func proposeCopyChangeHandler(uc *app.ProposeCopyChange) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		change := domain.CopyChange{PrimaryText: req.GetString("primary_text", ""), Headline: req.GetString("headline", "")}
		p, err := uc.Execute(ctx, strings.TrimSpace(req.GetString("ad_id", "")), change)
		if err != nil {
			slog.Error("propose_copy_change falló", "tool", "propose_copy_change", "kind", domain.KindOf(err), "error", err.Error())
			return mcp.NewToolResultError(messageForError(err)), nil
		}
		return mcp.NewToolResultText(formatCopyChangeProposal(p)), nil
	}
}

func formatCopyChangeProposal(p domain.Proposal) string {
	d := p.CopyChange
	var b strings.Builder
	b.WriteString("Propuesta lista (todavía no cambié nada):\n")
	fmt.Fprintf(&b, "• Cambiar el texto del anuncio \"%s\" (%s).\n", p.EntityName, p.TargetID())
	if d.Change.PrimaryText != "" {
		fmt.Fprintf(&b, "• Texto principal: hoy %s → \"%s\".\n", textsES(d.Before.PrimaryTexts), d.Change.PrimaryText)
	}
	if d.Change.Headline != "" {
		fmt.Fprintf(&b, "• Título: hoy %s → \"%s\".\n", textsES(d.Before.Headlines), d.Change.Headline)
	}
	keepFirst(&b, "El texto principal", d.Change.PrimaryText, d.Before.PrimaryTexts)
	keepFirst(&b, "El título", d.Change.Headline, d.Before.Headlines)
	b.WriteString("• El video o la imagen, el link y el botón quedan iguales. Meta revisa el anuncio de nuevo antes de entregarlo.\n")
	fmt.Fprintf(&b, "• La recomendación a aprobar tiene que ser: target_type=ad, target_id=%s, type=copy_change, variable_changed=copy, main_value=%s\n",
		p.TargetID(), d.Change.MainValue())
	fmt.Fprintf(&b, "• Para aplicarlo, confirmá con la tool confirm_action usando proposal_id=%s\n", p.ID)
	fmt.Fprintf(&b, "• La propuesta vence a las %s.", p.ExpiresAt.Format("15:04"))
	return b.String()
}

// keepFirst avisa que un campo que no cambia pierde sus variantes: el
// creativo nuevo tiene un solo texto por campo (DECISIONES.md #45).
func keepFirst(b *strings.Builder, field, changed string, now []string) {
	if changed != "" || len(now) < 2 {
		return
	}
	fmt.Fprintf(b, "• %s no cambia, pero tiene %d variantes: queda sólo la primera (\"%s\").\n", field, len(now), now[0])
}

// textsES muestra el texto actual: uno entre comillas, o las variantes.
func textsES(texts []string) string {
	switch len(texts) {
	case 0:
		return "sin texto"
	case 1:
		return fmt.Sprintf("\"%s\"", texts[0])
	}
	quoted := make([]string, len(texts))
	for i, t := range texts {
		quoted[i] = fmt.Sprintf("\"%s\"", t)
	}
	return fmt.Sprintf("%d variantes (%s), que pasan a ser una sola", len(texts), strings.Join(quoted, ", "))
}

func formatCopyChangeConfirmation(p domain.Proposal) string {
	return fmt.Sprintf("✅ Hecho. Cambié el texto del anuncio \"%s\" (creativo nuevo %s). Meta lo revisa de nuevo antes de entregarlo; el estado del anuncio no cambió.",
		p.EntityName, p.ResultID)
}
