package mcp

import (
	"context"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

// pixelStatsTool define el esquema de get_pixel_stats.
func pixelStatsTool() mcp.Tool {
	return mcp.NewTool("get_pixel_stats",
		mcp.WithDescription("Cuenta las visitas (PageView), los carritos (AddToCart) y las compras (Purchase) que registró el píxel de la tienda en las últimas 24 horas, 3 días y 7 días. Es todo el tráfico de la web, no sólo el que vino de anuncios. Sirve para ver si la tienda recibe visitas y cuántas terminan en carrito o compra. Sólo lectura."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithString("pixel_id",
			mcp.Description("Id del píxel. Opcional: si la cuenta tiene un solo píxel, se usa ese."),
		),
	)
}

// pixelStatsHandler construye el handler de get_pixel_stats.
func pixelStatsHandler(uc *app.GetPixelStats) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		stats, err := uc.Execute(ctx, req.GetString("pixel_id", ""))
		if err != nil {
			return jsonFailMsg("get_pixel_stats", err, pixelErrorMessage(err)), nil
		}
		return jsonOK(toPixelDTO(stats), ""), nil
	}
}

// pixelErrorMessage explica los errores propios de elegir el píxel; el resto
// cae en el mensaje genérico.
func pixelErrorMessage(err error) string {
	switch domain.KindOf(err) {
	case domain.KindNotFound:
		return "No encontré el píxel: la cuenta no tiene ninguno disponible o el id indicado no es de esta cuenta."
	case domain.KindInvalidInput:
		return "La cuenta tiene más de un píxel: indicá cuál con pixel_id."
	default:
		return messageForError(err)
	}
}
