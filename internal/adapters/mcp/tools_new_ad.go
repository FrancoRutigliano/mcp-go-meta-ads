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
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

func proposeNewAdTool() mcp.Tool {
	return mcp.NewTool("propose_new_ad",
		mcp.WithDescription("Paso 1 de 2 (SIN efecto): propone crear un anuncio nuevo en un conjunto, con un archivo del bucket (list_creatives) o con la foto del producto en Tiendanube. El anuncio nace PAUSADO: activarlo es otra propuesta. Chequea que el producto esté publicado y con stock. Un video usa la foto del producto de miniatura. Devuelve un proposal_id y los datos exactos de la recomendación a aprobar (target_type=adset, type=new_ad, variable creative). NO cambia nada en Meta; se aplica con confirm_action."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithString("adset_id", mcp.Required(), mcp.Description("Id del conjunto donde va el anuncio.")),
		mcp.WithNumber("product_id", mcp.Required(), mcp.Description("Id del producto de Tiendanube que promociona (se chequea el stock).")),
		mcp.WithString("creative_key", mcp.Description("Clave del archivo en el bucket (.jpg, .png, .mp4 o .mov). Vacío = la foto del producto.")),
		mcp.WithString("primary_text", mcp.Required(), mcp.Description("Texto principal (hasta 2200 caracteres).")),
		mcp.WithString("headline", mcp.Required(), mcp.Description("Título (hasta 255 caracteres).")),
		mcp.WithString("cta", mcp.Description("Botón: SHOP_NOW (por defecto), BUY_NOW, ORDER_NOW, LEARN_MORE, GET_OFFER o SEE_MORE.")),
		mcp.WithString("link_url", mcp.Description("Link https del anuncio. Vacío = el link del producto en la tienda.")),
	)
}

func proposeNewAdHandler(uc *app.ProposeNewAd) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		in := domain.NewAdRequest{
			AdSetID: strings.TrimSpace(req.GetString("adset_id", "")), ProductID: int64(req.GetFloat("product_id", 0)),
			Media: req.GetString("creative_key", ""), PrimaryText: req.GetString("primary_text", ""),
			Headline: req.GetString("headline", ""), CTA: req.GetString("cta", ""), Link: req.GetString("link_url", ""),
		}
		p, err := uc.Execute(ctx, in)
		if err != nil {
			slog.Error("propose_new_ad falló", "tool", "propose_new_ad", "kind", domain.KindOf(err), "error", err.Error())
			return mcp.NewToolResultError(messageForError(err)), nil
		}
		return mcp.NewToolResultText(formatNewAdProposal(p)), nil
	}
}

func formatNewAdProposal(p domain.Proposal) string {
	d := p.NewAd
	r := d.Request
	var b strings.Builder
	b.WriteString("Propuesta lista (todavía no cambié nada):\n")
	fmt.Fprintf(&b, "• Crear el anuncio \"%s\" en el conjunto \"%s\" (%s), PAUSADO.\n", d.AdName(), p.EntityName, p.TargetID())
	fmt.Fprintf(&b, "• Producto: %s (%d), publicado y con stock.\n", d.ProductName, r.ProductID)
	fmt.Fprintf(&b, "• %s\n", mediaES(d))
	fmt.Fprintf(&b, "• Texto principal: \"%s\".\n• Título: \"%s\".\n• Botón %s → %s\n", r.PrimaryText, r.Headline, r.CTA, r.Link)
	b.WriteString("• No gasta: nace pausado. Activarlo es otra propuesta con su aprobación. Meta lo revisa antes de entregarlo.\n")
	fmt.Fprintf(&b, "• La recomendación a aprobar tiene que ser: target_type=adset, target_id=%s, type=new_ad, variable_changed=creative, main_value=%s\n",
		p.TargetID(), r.MainValue())
	fmt.Fprintf(&b, "• Para aplicarlo, confirmá con la tool confirm_action usando proposal_id=%s\n", p.ID)
	fmt.Fprintf(&b, "• La propuesta vence a las %s.", p.ExpiresAt.Format("15:04"))
	return b.String()
}

func mediaES(d *domain.NewAdDraft) string {
	switch {
	case d.Request.Media == domain.MediaFromStore:
		return "Imagen: la foto del producto en Tiendanube."
	case d.Kind == domain.MediaVideo:
		return fmt.Sprintf("Video del bucket: %s (miniatura: la foto del producto). Al confirmar, Meta lo procesa; puede tardar unos minutos.", d.Request.Media)
	default:
		return fmt.Sprintf("Imagen del bucket: %s.", d.Request.Media)
	}
}

func formatNewAdConfirmation(p domain.Proposal) string {
	return fmt.Sprintf("✅ Hecho. Creé el anuncio \"%s\" (%s) en el conjunto \"%s\". Está PAUSADO: no gasta hasta que se apruebe activarlo. Meta lo revisa antes de entregarlo.",
		p.After, p.ResultID, p.EntityName)
}

// newAdMessage explica por qué no se propone o no se crea un anuncio nuevo.
func newAdMessage(err error) (string, bool) {
	switch {
	case errors.Is(err, domain.ErrProductNotSellable):
		return "No armo el anuncio: el producto no está publicado o no tiene stock en Tiendanube, y no se promocionan productos sin stock.", true
	case errors.Is(err, domain.ErrNoProductImage):
		return "El producto no tiene foto en Tiendanube. Pasá un archivo del bucket en creative_key (mirá list_creatives).", true
	case errors.Is(err, domain.ErrVideoNotReady):
		return "Meta todavía está procesando el video, así que no creé el anuncio (no gasta nada). " +
			"Proponelo de nuevo en unos minutos: el video ya va a estar listo.", true
	case errors.Is(err, domain.ErrInvalidNewAd):
		return "El anuncio no es válido: " + reasonAfter(err.Error(), domain.ErrInvalidNewAd.Error()+": ") + ".", true
	case errors.Is(err, creative.ErrNotFound):
		return "Ese archivo no está en el bucket. Mirá los que hay con list_creatives.", true
	case errors.Is(err, creative.ErrInvalidKey):
		return "Esa clave no es de un archivo del bucket: tiene que estar en una de sus carpetas (mirá list_creatives).", true
	}
	return "", false
}
