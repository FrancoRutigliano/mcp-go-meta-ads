package mcp

import (
	"context"
	"log/slog"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

// recommendationsHandler construye el handler de get_recommendations.
func recommendationsHandler(uc *app.GetRecommendations) server.ToolHandlerFunc {
	return func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		rep, err := uc.Execute(ctx)
		if err != nil {
			slog.Error("get_recommendations falló", "tool", "get_recommendations",
				"kind", domain.KindOf(err), "error", err.Error())
			return mcp.NewToolResultError(messageForError(err)), nil
		}
		return mcp.NewToolResultText(formatRecommendations(rep)), nil
	}
}

// recommendationsTool define el esquema de get_recommendations.
func recommendationsTool() mcp.Tool {
	return mcp.NewTool("get_recommendations",
		mcp.WithDescription("Muestra las recomendaciones oficiales de Meta para la cuenta (por ejemplo presupuesto limitado, fatiga del creativo o estructura fragmentada) y el puntaje de oportunidad de 0 a 100. Es de sólo lectura: no aplica ninguna recomendación; eso se hace desde el Administrador de anuncios."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
	)
}
