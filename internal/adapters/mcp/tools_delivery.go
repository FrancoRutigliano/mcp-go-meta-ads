package mcp

import (
	"context"
	"log/slog"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

const badRangeMessage = "Indicá ambas fechas (desde y hasta) en formato AAAA-MM-DD, o ninguna para usar los últimos 30 días."

// adSetPerformanceHandler construye el handler de get_adset_performance.
func adSetPerformanceHandler(uc *app.GetAdSetPerformance) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		rng, ok := parseOptionalRange(req.GetString("since", ""), req.GetString("until", ""))
		if !ok {
			return mcp.NewToolResultError(badRangeMessage), nil
		}

		perf, err := uc.Execute(ctx, req.GetString("campaign_id", ""), rng)
		if err != nil {
			slog.Error("get_adset_performance falló", "tool", "get_adset_performance",
				"kind", domain.KindOf(err), "error", err.Error())
			return mcp.NewToolResultError(messageForError(err)), nil
		}
		return mcp.NewToolResultText(formatAdSetPerformance(perf)), nil
	}
}

// dailyTrendHandler construye el handler de get_daily_trend.
func dailyTrendHandler(uc *app.GetDailyTrend) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		level := domain.InsightLevel(req.GetString("level", ""))
		if !level.Valid() {
			return mcp.NewToolResultError(
				"Indicá el nivel: 'campaign' (campañas), 'adset' (conjuntos de anuncios) o 'ad' (anuncios).",
			), nil
		}
		rng, ok := parseOptionalRange(req.GetString("since", ""), req.GetString("until", ""))
		if !ok {
			return mcp.NewToolResultError(badRangeMessage), nil
		}
		if rng != nil && rng.Days() > domain.MaxDailyRangeDays {
			return mcp.NewToolResultError(
				"La serie día por día admite hasta 90 días. Pedí un período más corto.",
			), nil
		}

		trend, err := uc.Execute(ctx, level, req.GetString("entity_id", ""), rng)
		if err != nil {
			slog.Error("get_daily_trend falló", "tool", "get_daily_trend",
				"kind", domain.KindOf(err), "error", err.Error())
			return mcp.NewToolResultError(messageForError(err)), nil
		}
		return mcp.NewToolResultText(formatDailyTrend(trend)), nil
	}
}

// adSetPerformanceTool define el esquema de get_adset_performance.
func adSetPerformanceTool() mcp.Tool {
	return mcp.NewTool("get_adset_performance",
		mcp.WithDescription("Lista el rendimiento por conjunto de anuncios (público), de mejor a peor, con su estado de entrega, su fase de aprendizaje y su configuración de puja y optimización. Es el nivel correcto para evaluar cuando el presupuesto vive en los conjuntos. Cada conjunto se evalúa según el objetivo de su campaña (ventas, tráfico, reconocimiento, etc.). Si un conjunto está en aprendizaje, sus resultados son preliminares. Si no se indica período, usa los últimos 30 días."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithString("campaign_id",
			mcp.Description("ID de una campaña específica. Si se omite, lista los conjuntos de toda la cuenta."),
		),
		mcp.WithString("since",
			mcp.Description("Fecha de inicio del período en formato AAAA-MM-DD. Opcional (junto con 'until')."),
		),
		mcp.WithString("until",
			mcp.Description("Fecha de fin del período en formato AAAA-MM-DD. Opcional (junto con 'since')."),
		),
	)
}

// dailyTrendTool define el esquema de get_daily_trend.
func dailyTrendTool() mcp.Tool {
	return mcp.NewTool("get_daily_trend",
		mcp.WithDescription("Muestra el rendimiento día por día (gasto, impresiones, clics en enlace, costo por clic en enlace y compras) de campañas, conjuntos o anuncios, y avisa si el costo por clic en enlace se desvió más de un 50% de lo normal durante 3 días o más seguidos. Sirve para ver tendencias, fatiga, ritmo de gasto y estacionalidad, que los totales del período esconden. Admite hasta 90 días; si no se indica período, usa los últimos 30."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithString("level",
			mcp.Required(),
			mcp.Description("Nivel de la serie: campañas, conjuntos de anuncios o anuncios."),
			mcp.Enum("campaign", "adset", "ad"),
		),
		mcp.WithString("entity_id",
			mcp.Description("ID de una campaña, conjunto o anuncio para acotar la serie. Si se omite, trae todas las entidades del nivel en la cuenta."),
		),
		mcp.WithString("since",
			mcp.Description("Fecha de inicio del período en formato AAAA-MM-DD. Opcional (junto con 'until')."),
		),
		mcp.WithString("until",
			mcp.Description("Fecha de fin del período en formato AAAA-MM-DD. Opcional (junto con 'since')."),
		),
	)
}
