package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

const (
	defaultLookalikeCountry = "AR"
	// smallAudienceFloor: hasta acá Meta informa un piso (20 o 1.000), no el tamaño.
	smallAudienceFloor = 1000
	// invalidNumber hace fallar la validación cuando un número no es entero.
	invalidNumber = -1
)

func getAudiencesTool() mcp.Tool {
	return mcp.NewTool("get_audiences",
		mcp.WithDescription("Lista los públicos de la cuenta: personalizados (sitio, Instagram, listas), similares y guardados, con su id, su tamaño aproximado y si Meta avisa algo. Sólo lectura."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
	)
}

func getAudiencesHandler(uc *app.GetAudiences) server.ToolHandlerFunc {
	return func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		list, err := uc.Execute(ctx)
		if err != nil {
			slog.Error("get_audiences falló", "tool", "get_audiences", "kind", domain.KindOf(err), "error", err.Error())
			return mcp.NewToolResultError(messageForError(err)), nil
		}
		return mcp.NewToolResultText(formatAudienceList(list)), nil
	}
}

var audienceGroups = []struct {
	kind  domain.AudienceListKind
	title string
}{
	{domain.AudienceListCustom, "Personalizados"},
	{domain.AudienceListLookalike, "Similares"},
	{domain.AudienceListSaved, "Guardados (segmentación)"},
}

func formatAudienceList(list []domain.AudienceInfo) string {
	if len(list) == 0 {
		return "La cuenta no tiene públicos."
	}
	var b strings.Builder
	for _, g := range audienceGroups {
		var lines []string
		for _, a := range list {
			if a.Kind == g.kind {
				lines = append(lines, audienceLine(a))
			}
		}
		if len(lines) > 0 {
			fmt.Fprintf(&b, "%s:\n%s\n", g.title, strings.Join(lines, "\n"))
		}
	}
	return strings.TrimSpace(b.String())
}

func audienceLine(a domain.AudienceInfo) string {
	size := "Meta no informa el tamaño"
	switch {
	case a.SizeKnown() && a.SizeHigh <= smallAudienceFloor:
		// Meta no da el número de los públicos chicos: informa un piso.
		size = "menos de 1.000 personas"
	case a.SizeKnown():
		size = fmt.Sprintf("%s a %s personas", groupThousands(a.SizeLow), groupThousands(a.SizeHigh))
	}
	line := fmt.Sprintf("• %s (id %s): %s.", a.Name, a.ID, size)
	if !a.Ready {
		line += " Meta todavía no lo puede usar."
	}
	if a.Status != "" {
		line += " Aviso de Meta: " + a.Status
	}
	return line
}

func proposeAudienceTool() mcp.Tool {
	return mcp.NewTool("propose_audience",
		mcp.WithDescription("Paso 1 de 2 (SIN efecto): propone crear un público personalizado o similar y devuelve un proposal_id y los datos exactos de la recomendación que hay que aprobar. NO crea nada en Meta; para aplicarlo hay que confirmar con confirm_action y una recomendación aprobada (target_type=account, type=new_audience). Crear un público no gasta: se usa recién cuando un conjunto lo incluye."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithString("kind", mcp.Required(),
			mcp.Enum("visitors", "add_to_cart", "checkout", "purchasers", "ig_engaged", "ig_followers", "lookalike"),
			mcp.Description("visitors: visitaron el sitio; add_to_cart: agregaron al carrito; checkout: iniciaron el pago; purchasers: compraron (los cuatro del píxel); ig_engaged: interactuaron con la cuenta de Instagram; ig_followers: siguen la cuenta de Instagram (sin días); lookalike: similar a otro público.")),
		mcp.WithNumber("days", mcp.Description("Cuántos días hacia atrás, entero. Píxel: 1 a 180. ig_engaged: 1 a 365. No va en ig_followers ni lookalike.")),
		mcp.WithString("origin_audience_id", mcp.Description("Sólo lookalike: id del público personalizado de origen (ver get_audiences).")),
		mcp.WithString("country", mcp.Description("Sólo lookalike: país en 2 letras. Por defecto AR.")),
		mcp.WithNumber("percent", mcp.Description("Sólo lookalike: de 1 (más parecido, más chico) a 10 (más grande).")),
	)
}

func proposeAudienceHandler(uc *app.ProposeAudience) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		p, err := uc.Execute(ctx, audienceSpecFrom(req))
		if err != nil {
			slog.Error("propose_audience falló", "tool", "propose_audience", "kind", domain.KindOf(err), "error", err.Error())
			return mcp.NewToolResultError(messageForError(err)), nil
		}
		return mcp.NewToolResultText(formatAudienceProposal(p)), nil
	}
}

func audienceSpecFrom(req mcp.CallToolRequest) domain.AudienceSpec {
	kind := domain.AudienceKind(strings.ToLower(strings.TrimSpace(req.GetString("kind", ""))))
	if kind != domain.AudienceLookalike {
		return domain.AudienceSpec{Kind: kind, Days: wholeNumber(req, "days")}
	}
	country := strings.ToUpper(strings.TrimSpace(req.GetString("country", "")))
	if country == "" {
		country = defaultLookalikeCountry
	}
	return domain.AudienceSpec{Kind: kind, OriginID: strings.TrimSpace(req.GetString("origin_audience_id", "")),
		Country: country, Percent: wholeNumber(req, "percent")}
}

// wholeNumber lee un número entero; con decimales devuelve un valor inválido,
// para que se rechace en vez de redondearse en silencio.
func wholeNumber(req mcp.CallToolRequest, name string) int {
	f := req.GetFloat(name, 0)
	if f != math.Trunc(f) {
		return invalidNumber
	}
	return int(f)
}

var audienceWho = map[domain.AudienceKind]string{
	domain.AudienceVisitors:    "personas que visitaron el sitio",
	domain.AudienceAddToCart:   "personas que agregaron algo al carrito",
	domain.AudienceCheckout:    "personas que iniciaron el pago",
	domain.AudiencePurchasers:  "personas que compraron",
	domain.AudienceIGEngaged:   "personas que interactuaron con la cuenta de Instagram",
	domain.AudienceIGFollowers: "personas que siguen la cuenta de Instagram",
}

// audienceDescription explica en criollo quién entra en el público.
func audienceDescription(d domain.AudienceDraft) string {
	s := d.Spec
	if s.Kind == domain.AudienceLookalike {
		return fmt.Sprintf("el %d %% más parecido de %s a \"%s\" (público %s)", s.Percent, s.Country, d.SourceName, d.SourceID)
	}
	source := "píxel " + d.SourceID
	if s.Source() == domain.SourceInstagram {
		source = "Instagram " + d.SourceID
	}
	if s.Kind == domain.AudienceIGFollowers {
		return fmt.Sprintf("%s hoy (%s)", audienceWho[s.Kind], source)
	}
	return fmt.Sprintf("%s en los últimos %d días (%s)", audienceWho[s.Kind], s.Days, source)
}

func formatAudienceProposal(p domain.Proposal) string {
	d := p.Audience
	var b strings.Builder
	b.WriteString("Propuesta lista (todavía no creé nada):\n")
	fmt.Fprintf(&b, "• Público a crear: \"%s\": %s.\n", d.Name, audienceDescription(*d))
	b.WriteString("• No gasta: el público se usa recién cuando un conjunto lo incluye.\n")
	fmt.Fprintf(&b, "• La recomendación a aprobar tiene que ser: target_type=account, target_id=%s, type=new_audience, variable_changed=audience, main_value=%s\n",
		p.TargetID(), p.After)
	fmt.Fprintf(&b, "• Para aplicarlo, confirmá con la tool confirm_action usando proposal_id=%s\n", p.ID)
	fmt.Fprintf(&b, "• La propuesta vence a las %s.", p.ExpiresAt.Format("15:04"))
	return b.String()
}

func formatAudienceConfirmation(p domain.Proposal) string {
	name := ""
	if p.Audience != nil {
		name = p.Audience.Name
	}
	return fmt.Sprintf("✅ Hecho. Se creó el público \"%s\" (id %s). Meta tarda un rato en llenarlo: "+
		"cuando esté listo aparece con su tamaño en get_audiences.", name, p.ResultID)
}
