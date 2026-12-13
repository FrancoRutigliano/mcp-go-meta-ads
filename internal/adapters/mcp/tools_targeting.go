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

const defaultSearchCountry = "AR"

var targetingDimES = map[domain.TargetingDimension]string{
	domain.DimAge:              "Edad",
	domain.DimGender:           "Sexo",
	domain.DimCountries:        "Países",
	domain.DimRegions:          "Provincias o regiones",
	domain.DimCities:           "Ciudades",
	domain.DimInterests:        "Intereses",
	domain.DimIncludeAudiences: "Públicos incluidos",
	domain.DimExcludeAudiences: "Públicos excluidos",
}

func getAdSetTargetingTool() mcp.Tool {
	return mcp.NewTool("get_adset_targeting",
		mcp.WithDescription("Muestra la segmentación de un conjunto: edad, sexo, ubicación, intereses y públicos incluidos y excluidos, cada uno con el valor exacto que usa propose_audience_change. Sólo lectura."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithString("adset_id", mcp.Required(), mcp.Description("Id del conjunto.")),
	)
}

func getAdSetTargetingHandler(uc *app.GetAdSetTargeting) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		set, err := uc.Execute(ctx, strings.TrimSpace(req.GetString("adset_id", "")))
		if err != nil {
			slog.Error("get_adset_targeting falló", "tool", "get_adset_targeting", "kind", domain.KindOf(err), "error", err.Error())
			return mcp.NewToolResultError(messageForError(err)), nil
		}
		return mcp.NewToolResultText(formatAdSetTargeting(set)), nil
	}
}

func formatAdSetTargeting(set domain.AdSetTargeting) string {
	t := set.Targeting
	var b strings.Builder
	fmt.Fprintf(&b, "Segmentación del conjunto \"%s\" (id %s, %s):\n", set.Name, set.ID, statusES(set.Status))
	for _, dim := range domain.TargetingDimensions() {
		fmt.Fprintf(&b, "• %s: %s\n", targetingDimES[dim], dimensionValue(t, dim))
	}
	advantage := "no"
	if t.AdvantageAudience() {
		advantage = "sí (Meta puede ampliar el público; la edad, el sexo, los intereses y los públicos incluidos son sugerencias)"
	}
	if other := t.OtherLocations(); len(other) > 0 {
		fmt.Fprintf(&b, "• Otras ubicaciones (el MCP no las edita; un cambio de ubicación las reemplaza): %s\n", strings.Join(other, ", "))
	}
	fmt.Fprintf(&b, "• Advantage+ audiencia: %s\n", advantage)
	b.WriteString("Lo demás (plataformas y ubicaciones de los anuncios, Advantage+) no se toca al cambiar una parte.")
	return b.String()
}

// dimensionValue muestra el valor exacto y, en las listas, los nombres.
func dimensionValue(t domain.Targeting, dim domain.TargetingDimension) string {
	current := t.Current(dim)
	if dim == domain.DimAge || dim == domain.DimGender {
		return current
	}
	items := t.Items(dim)
	if len(items) == 0 {
		return string(dim) + ": ninguno"
	}
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = fmt.Sprintf("%s (%s)", nameOr(it.Name, it.ID), it.ID)
	}
	return fmt.Sprintf("%s → %s", current, strings.Join(names, ", "))
}

func searchTargetingTool() mcp.Tool {
	return mcp.NewTool("search_targeting",
		mcp.WithDescription("Busca intereses, provincias o ciudades y devuelve el id o la clave que pide propose_audience_change. Sólo lectura."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithString("kind", mcp.Required(), mcp.Enum("interest", "region", "city"),
			mcp.Description("interest: intereses; region: provincias o regiones; city: ciudades.")),
		mcp.WithString("query", mcp.Required(), mcp.Description("Texto a buscar, ej. sombrero o Córdoba.")),
		mcp.WithString("country", mcp.Description("Sólo region y city: país en 2 letras. Por defecto AR.")),
	)
}

func searchTargetingHandler(uc *app.SearchTargeting) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		country := strings.ToUpper(strings.TrimSpace(req.GetString("country", "")))
		if country == "" {
			country = defaultSearchCountry
		}
		s := domain.TargetingSearch{Kind: domain.TargetingSearchKind(strings.TrimSpace(req.GetString("kind", ""))),
			Query: req.GetString("query", ""), Country: country}
		opts, err := uc.Execute(ctx, s)
		if err != nil {
			slog.Error("search_targeting falló", "tool", "search_targeting", "kind", domain.KindOf(err), "error", err.Error())
			return mcp.NewToolResultError(messageForError(err)), nil
		}
		return mcp.NewToolResultText(formatTargetingOptions(s, opts)), nil
	}
}

func formatTargetingOptions(s domain.TargetingSearch, opts []domain.TargetingOption) string {
	if len(opts) == 0 {
		return fmt.Sprintf("Meta no encontró nada para \"%s\".", strings.TrimSpace(s.Query))
	}
	lines := make([]string, len(opts))
	for i, o := range opts {
		line := fmt.Sprintf("• %s (id %s)", o.Name, o.ID)
		if o.Detail != "" {
			line += ": " + o.Detail
		}
		if o.SizeLow >= 0 && o.SizeHigh > 0 {
			line += fmt.Sprintf(", %s a %s personas", groupThousands(o.SizeLow), groupThousands(o.SizeHigh))
		}
		lines[i] = line
	}
	return "Resultados:\n" + strings.Join(lines, "\n")
}

func proposeAudienceChangeTool() mcp.Tool {
	return mcp.NewTool("propose_audience_change",
		mcp.WithDescription("Paso 1 de 2 (SIN efecto): propone cambiar UNA parte de la segmentación de un conjunto y devuelve un proposal_id y los datos exactos de la recomendación a aprobar (target_type=adset, type=audience_change, variable_changed=audience). NO cambia nada en Meta; se aplica con confirm_action. Lo demás de la segmentación queda igual."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithString("adset_id", mcp.Required(), mcp.Description("Id del conjunto.")),
		mcp.WithString("change", mcp.Required(), mcp.Description(
			"El cambio, una sola parte: age:25-45 (18 a 65) · gender:female|male|all · countries:AR,UY · "+
				"regions:<claves> · cities:<clave>@<km>,… (17 a 80 km) · interests:<ids> (vacío = sin intereses) · "+
				"include_audiences:<ids> · exclude_audiences:<ids> (vacío = ninguno). La lista reemplaza a la actual; "+
				"los países, regiones y ciudades se reemplazan entre sí. Las claves e ids salen de search_targeting y get_audiences.")),
	)
}

func proposeAudienceChangeHandler(uc *app.ProposeTargeting) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		change, err := domain.ParseTargetingChange(req.GetString("change", ""))
		if err == nil {
			var p domain.Proposal
			p, err = uc.Execute(ctx, strings.TrimSpace(req.GetString("adset_id", "")), change)
			if err == nil {
				return mcp.NewToolResultText(formatTargetingProposal(p)), nil
			}
		}
		slog.Error("propose_audience_change falló", "tool", "propose_audience_change", "kind", domain.KindOf(err), "error", err.Error())
		return mcp.NewToolResultError(messageForError(err)), nil
	}
}

func formatTargetingProposal(p domain.Proposal) string {
	d := p.Targeting
	var b strings.Builder
	b.WriteString("Propuesta lista (todavía no cambié nada):\n")
	fmt.Fprintf(&b, "• Conjunto \"%s\" de la campaña \"%s\".\n", p.EntityName, nameOr(p.CampaignName, p.CampaignID))
	fmt.Fprintf(&b, "• %s: %s → %s%s\n", targetingDimES[d.Change.Dimension], p.Before, p.After, audienceNames(d))
	if d.Suggestion {
		b.WriteString("• ⚠️ El conjunto usa Advantage+ audiencia: Meta toma esto como sugerencia y puede mostrar el anuncio fuera de eso.\n")
	}
	if d.Change.Dimension.IsLocation() {
		b.WriteString("• La ubicación nueva reemplaza a la anterior (países, regiones y ciudades).\n")
	}
	if len(d.ReplacedLocations) > 0 {
		fmt.Fprintf(&b, "• ⚠️ También se reemplaza esta ubicación actual: %s.\n", strings.Join(d.ReplacedLocations, ", "))
	}
	b.WriteString("• No suma gasto: el presupuesto queda igual. Cambiar la segmentación reinicia el aprendizaje del conjunto.\n")
	fmt.Fprintf(&b, "• La recomendación a aprobar tiene que ser: target_type=adset, target_id=%s, type=audience_change, variable_changed=audience, main_value=%s\n",
		p.TargetID(), p.After)
	fmt.Fprintf(&b, "• Para aplicarlo, confirmá con la tool confirm_action usando proposal_id=%s\n", p.ID)
	fmt.Fprintf(&b, "• La propuesta vence a las %s.", p.ExpiresAt.Format("15:04"))
	return b.String()
}

func audienceNames(d *domain.TargetingDraft) string {
	if len(d.AudienceNames) == 0 {
		return ""
	}
	names := make([]string, 0, len(d.Change.Values))
	for _, id := range d.Change.Values {
		names = append(names, fmt.Sprintf("\"%s\"", d.AudienceNames[id]))
	}
	return " (" + strings.Join(names, ", ") + ")"
}

func formatTargetingConfirmation(p domain.Proposal) string {
	dim := domain.TargetingDimension(p.Field)
	msg := fmt.Sprintf("✅ Hecho. En el conjunto \"%s\" cambió %s: %s → %s.",
		nameOr(p.EntityName, p.EntityID), strings.ToLower(targetingDimES[dim]), p.Before, p.After)
	if p.Targeting != nil && len(p.Targeting.ReplacedLocations) > 0 {
		return msg + " Se reemplazó también: " + strings.Join(p.Targeting.ReplacedLocations, ", ") + ". El resto de la segmentación quedó igual."
	}
	return msg + " El resto de la segmentación quedó igual."
}
