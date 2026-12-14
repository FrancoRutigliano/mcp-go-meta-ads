package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

func proposeNewCampaignTool() mcp.Tool {
	return mcp.NewTool("propose_new_campaign",
		mcp.WithDescription("Paso 1 de 2 (SIN efecto): propone crear una campaña de VENTAS con un conjunto: presupuesto diario en el conjunto, optimización por compras del píxel y ubicaciones automáticas (Advantage+). La campaña y el conjunto nacen PAUSADOS y sin anuncios; los anuncios se suman después (propose_duplicate con level=ad hacia el conjunto nuevo). Devuelve un proposal_id y los datos exactos de la recomendación a aprobar (type=new_campaign). NO cambia nada en Meta; se aplica con confirm_action. Activar es otra propuesta (propose_adset_status), que reserva el presupuesto diario."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithString("name", mcp.Required(), mcp.Description("Nombre de la campaña (hasta 100 caracteres). El conjunto se llama igual, con \" - conjunto\" al final.")),
		mcp.WithNumber("daily_budget", mcp.Required(), mcp.Description("Presupuesto diario del conjunto en pesos argentinos (ej. 5000).")),
		mcp.WithArray("targeting", mcp.WithStringItems(), mcp.Description("Segmentación sobre la base (Argentina, 18 a 65 años, todos los sexos). Cada elemento cambia una parte, una sola vez, con la misma forma que propose_audience_change: age:25-45, gender:female, countries:AR,UY, regions:<clave>, cities:<clave>@<km>, interests:<id>,<id>, include_audiences:<id>, exclude_audiences:<id>. Va una sola ubicación (countries, regions o cities). Los ids salen de search_targeting y get_audiences.")),
	)
}

func proposeNewCampaignHandler(uc *app.ProposeNewCampaign) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		r, msg := newCampaignRequest(req)
		if msg != "" {
			return mcp.NewToolResultError(msg), nil
		}
		p, err := uc.Execute(ctx, r)
		if err != nil {
			slog.Error("propose_new_campaign falló", "tool", "propose_new_campaign", "kind", domain.KindOf(err), "error", err.Error())
			return mcp.NewToolResultError(newCampaignErrorMessage(err)), nil
		}
		return mcp.NewToolResultText(formatNewCampaignProposal(p)), nil
	}
}

// newCampaignRequest lee los parámetros. Devuelve un mensaje si alguno no se
// puede interpretar.
func newCampaignRequest(req mcp.CallToolRequest) (domain.NewCampaignRequest, string) {
	budget := req.GetFloat("daily_budget", 0)
	if budget <= 0 {
		return domain.NewCampaignRequest{}, "Falta el presupuesto diario en pesos (daily_budget), mayor a cero."
	}
	r := domain.NewCampaignRequest{Name: strings.TrimSpace(req.GetString("name", "")), DailyBudget: domain.MoneyFromPesos(budget)}
	for _, raw := range req.GetStringSlice("targeting", nil) {
		c, err := domain.ParseTargetingChange(raw)
		if err != nil {
			return domain.NewCampaignRequest{}, fmt.Sprintf("La parte de segmentación %q no se entiende: %s", raw, newCampaignErrorMessage(err))
		}
		r.Targeting = append(r.Targeting, c)
	}
	return r, ""
}

func newCampaignErrorMessage(err error) string {
	if errors.Is(err, domain.ErrNoAudienceSource) || errors.Is(err, domain.ErrAmbiguousAudienceSource) {
		return "Para optimizar por compras la cuenta tiene que tener un solo píxel, y no lo encontré (o hay más de uno, y no elijo a ciegas)."
	}
	return messageForError(err)
}

// reasonAfter es lo que sigue a prefix en msg (el motivo sin los prefijos de
// operación), o msg entero si prefix no aparece.
func reasonAfter(msg, prefix string) string {
	if i := strings.Index(msg, prefix); i >= 0 {
		return msg[i+len(prefix):]
	}
	return msg
}

func formatNewCampaignProposal(p domain.Proposal) string {
	d := p.NewCampaign
	var b strings.Builder
	b.WriteString("Propuesta lista (todavía no cambié nada):\n")
	fmt.Fprintf(&b, "• Crear la campaña de ventas \"%s\" con el conjunto \"%s\".\n", d.Name, domain.AdSetNameFor(d.Name))
	fmt.Fprintf(&b, "• Presupuesto diario del conjunto: %s. Optimiza por compras del píxel %s; ubicaciones automáticas.\n",
		formatMoney(d.DailyBudget), d.PixelID)
	b.WriteString("• Segmentación: " + campaignTargetingES(d) + "\n")
	b.WriteString("• Nacen pausados y sin anuncios: no gastan nada hasta sumar anuncios y activar el conjunto con otra propuesta aprobada.\n")
	fmt.Fprintf(&b, "• La recomendación a aprobar tiene que ser: target_type=account, target_id=%s, type=new_campaign, variable_changed=budget, main_value=%s\n",
		p.TargetID(), d.MainValue())
	fmt.Fprintf(&b, "• Para aplicarlo, confirmá con la tool confirm_action usando proposal_id=%s\n", p.ID)
	fmt.Fprintf(&b, "• La propuesta vence a las %s.", p.ExpiresAt.Format("15:04"))
	return b.String()
}

// campaignTargetingES lista la base y las partes pedidas, con los nombres de
// los públicos cuando se conocen.
func campaignTargetingES(d *domain.CampaignDraft) string {
	parts := []string{"base Argentina, 18 a 65 años, todos los sexos"}
	for _, c := range d.Changes {
		part := c.Canonical()
		for _, id := range c.Values {
			if name, ok := d.AudienceNames[id]; ok {
				part += fmt.Sprintf(" (%s)", name)
			}
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "; ")
}

func formatNewCampaignConfirmation(p domain.Proposal) string {
	name := p.After
	if p.NewCampaign != nil {
		name = p.NewCampaign.Name
	}
	return fmt.Sprintf("✅ Hecho. Creé la campaña \"%s\" (id %s) con su conjunto (id %s). Las dos quedaron pausadas y sin anuncios, así que no gastan. "+
		"Para sumar anuncios: propose_duplicate con level=ad y destination_id=%s. Para que gaste: propose_adset_status con action=activate.",
		name, p.ResultID, p.ResultAdSetID, p.ResultAdSetID)
}

// campaignPartialMessage dice qué quedó creado cuando el conjunto falló.
func campaignPartialMessage(err error) string {
	var pe *domain.CampaignPartialError
	if !errors.As(err, &pe) {
		return "La campaña quedó a medias: revisá en el administrador de anuncios qué se creó (está pausada, así que no gasta)."
	}
	reason := "Meta no aceptó el conjunto"
	if msg, ok := domain.MetaUserMessage(pe.Cause); ok {
		reason += ": " + msg
	}
	if pe.Uncertain {
		reason = "Meta no confirmó la creación del conjunto; antes de repetir, fijate si la campaña ya tiene uno"
	}
	return fmt.Sprintf("La campaña quedó a medias: creé la campaña (id %s), pausada y vacía, así que no gasta, pero no su conjunto. %s. "+
		"Se puede borrar desde el administrador de anuncios o volver a pedir la campaña completa.", pe.CampaignID, reason)
}
