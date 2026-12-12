package mcp

import (
	"context"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// registryTools devuelve las herramientas del registro compartido (sección 5.5).
// Ninguna toca Meta: escriben sólo en la base del registro.
func registryTools(svc *registryapp.Service) []server.ServerTool {
	return []server.ServerTool{
		{Tool: logRecommendationTool(), Handler: logRecommendationHandler(svc)},
		{Tool: recommendationsLogTool(), Handler: recommendationsLogHandler(svc)},
		{Tool: approveRecommendationTool(), Handler: approveRecommendationHandler(svc)},
		{Tool: rejectRecommendationTool(), Handler: rejectRecommendationHandler(svc)},
		{Tool: logOutcomeTool(), Handler: logOutcomeHandler(svc)},
		{Tool: getLearningsTool(), Handler: getLearningsHandler(svc)},
		{Tool: upsertLearningTool(), Handler: upsertLearningHandler(svc)},
		{Tool: setAdStateTool(), Handler: setAdStateHandler(svc)},
		{Tool: getAdStatesTool(), Handler: getAdStatesHandler(svc)},
		{Tool: getSpendGuardTool(), Handler: getSpendGuardHandler(svc)},
		{Tool: setDailyCapTool(), Handler: setDailyCapHandler(svc)},
	}
}

// Anotaciones: lectura del registro, o escritura en el registro sin tocar Meta.
func registryRead() []mcp.ToolOption {
	return []mcp.ToolOption{mcp.WithReadOnlyHintAnnotation(true), mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true), mcp.WithOpenWorldHintAnnotation(false)}
}

func registryWrite() []mcp.ToolOption {
	return []mcp.ToolOption{mcp.WithReadOnlyHintAnnotation(false), mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(false), mcp.WithOpenWorldHintAnnotation(false)}
}

func newTool(name, desc string, annotations []mcp.ToolOption, params ...mcp.ToolOption) mcp.Tool {
	opts := append([]mcp.ToolOption{mcp.WithDescription(desc)}, params...)
	return mcp.NewTool(name, append(opts, annotations...)...)
}

func logRecommendationTool() mcp.Tool {
	return newTool("log_recommendation",
		"Registra una recomendación en estado proposed, con su hipótesis, efecto esperado y línea base. No cambia nada en Meta. Cada recomendación cambia UNA sola variable. Si la misma idea ya se probó y no mejoró, la guarda igual pero devuelve warning=repeated_failed_fingerprint. Responde JSON {ok, data, error}.",
		registryWrite(),
		mcp.WithString("target_type", mcp.Required(), mcp.Enum("campaign", "adset", "ad"), mcp.Description("Nivel sobre el que actúa.")),
		mcp.WithString("target_id", mcp.Required(), mcp.Description("Id del objeto en Meta.")),
		mcp.WithString("type", mcp.Required(), mcp.Enum("pause", "activate", "budget_up", "budget_down", "new_campaign", "new_ad", "new_variant", "audience_change", "copy_change", "keep")),
		mcp.WithString("variable_changed", mcp.Required(), mcp.Enum("audience", "copy", "creative", "voice", "budget", "status"), mcp.Description("La única variable que cambia.")),
		mcp.WithString("main_value", mcp.Description("El parámetro que cambia. Para budget_up y budget_down es el presupuesto nuevo en pesos, sin separadores de miles (ej. 12000): confirm_action sólo ejecuta ese monto exacto. Para pause y activate se ignora. En el resto, el id del público, el texto, etc. Se usa también para no repetir ideas.")),
		mcp.WithString("hypothesis", mcp.Required(), mcp.Description("Por qué se cree que va a funcionar.")),
		mcp.WithString("expected_effect", mcp.Required(), mcp.Description("Métrica y mejora esperada, ej. CPA -20 %.")),
		mcp.WithObject("baseline_metrics", mcp.Required(), mcp.Description("Métricas antes del cambio, ej. {\"cpa\": 9000, \"ctr\": 1.2}.")),
		mcp.WithNumber("cost_estimate", mcp.Description("Gasto estimado, en la moneda de la cuenta.")),
	)
}

func logRecommendationHandler(svc *registryapp.Service) server.ToolHandlerFunc {
	const tool = "log_recommendation"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		baseline, err := argMetrics(req, "baseline_metrics")
		if err != nil {
			return jsonFail(tool, err), nil
		}
		cost, err := argMoney(req, "cost_estimate")
		if err != nil {
			return jsonFail(tool, err), nil
		}
		rec, warn, err := svc.LogRecommendation(ctx, registry.NewRecommendationInput{
			TargetType: registry.TargetType(req.GetString("target_type", "")), TargetID: req.GetString("target_id", ""),
			Type: registry.Type(req.GetString("type", "")), Variable: registry.Variable(req.GetString("variable_changed", "")),
			MainValue: req.GetString("main_value", ""), Hypothesis: req.GetString("hypothesis", ""),
			ExpectedEffect: req.GetString("expected_effect", ""), Baseline: baseline, CostEstimate: cost,
		})
		if err != nil {
			return jsonFail(tool, err), nil
		}
		return jsonOK(toRecDTO(rec), warn), nil
	}
}

func recommendationsLogTool() mcp.Tool {
	return newTool("get_recommendations_log",
		"Lista las recomendaciones registradas, de la más nueva a la más vieja, con su estado. Consultala antes de recomendar para no repetir ideas. Responde JSON.",
		registryRead(),
		mcp.WithString("status", mcp.Enum("proposed", "approved", "rejected", "executed", "measured", "failed")),
		mcp.WithString("target_id", mcp.Description("Id del objeto en Meta.")),
		mcp.WithString("since", mcp.Description("AAAA-MM-DD: sólo las creadas desde esa fecha.")),
		mcp.WithString("variable", mcp.Enum("audience", "copy", "creative", "voice", "budget", "status")),
		mcp.WithNumber("limit", mcp.Description("Máximo de resultados (por defecto 50, tope 200).")),
	)
}

func recommendationsLogHandler(svc *registryapp.Service) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		list, err := svc.ListRecommendations(ctx, registryapp.RecommendationQuery{
			Status: registry.Status(req.GetString("status", "")), TargetID: req.GetString("target_id", ""),
			Since: req.GetString("since", ""), Variable: registry.Variable(req.GetString("variable", "")),
			Limit: req.GetInt("limit", 0),
		})
		if err != nil {
			return jsonFail("get_recommendations_log", err), nil
		}
		return jsonOK(toRecDTOs(list), ""), nil
	}
}

func approveRecommendationTool() mcp.Tool {
	return newTool("approve_recommendation",
		"Marca una recomendación como aprobada por Franco. Sólo funciona con una prueba verificable de que la aprobación es de Franco (proof); si no se puede verificar, responde approval_unverified y no aprueba nada. Una aprobación autoriza una sola ejecución y vence a las 48 horas. Responde JSON.",
		registryWrite(),
		mcp.WithNumber("id", mcp.Required(), mcp.Description("Id de la recomendación.")),
		mcp.WithString("approved_by", mcp.Required(), mcp.Description("Quién aprueba.")),
		mcp.WithString("proof", mcp.Description("Prueba de la aprobación de Franco.")),
	)
}

func approveRecommendationHandler(svc *registryapp.Service) server.ToolHandlerFunc {
	const tool = "approve_recommendation"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := argID(req, "id", true)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		rec, err := svc.ApproveRecommendation(ctx, id, req.GetString("approved_by", ""), req.GetString("proof", ""))
		if err != nil {
			return jsonFail(tool, err), nil
		}
		return jsonOK(toRecDTO(rec), ""), nil
	}
}

func rejectRecommendationTool() mcp.Tool {
	return newTool("reject_recommendation",
		"Marca una recomendación propuesta como rechazada, con su motivo. Responde JSON.",
		registryWrite(),
		mcp.WithNumber("id", mcp.Required(), mcp.Description("Id de la recomendación.")),
		mcp.WithString("reason", mcp.Required(), mcp.Description("Motivo del rechazo.")),
	)
}

func rejectRecommendationHandler(svc *registryapp.Service) server.ToolHandlerFunc {
	const tool = "reject_recommendation"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := argID(req, "id", true)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		rec, err := svc.RejectRecommendation(ctx, id, req.GetString("reason", ""))
		if err != nil {
			return jsonFail(tool, err), nil
		}
		return jsonOK(toRecDTO(rec), ""), nil
	}
}

func logOutcomeTool() mcp.Tool {
	return newTool("log_outcome",
		"Mide una recomendación ejecutada contra su línea base: calcula la variación % de cada métrica y el veredicto (improved si la métrica principal mejora más de 10 %, worse si empeora más de 10 %, same si no). Ventana mínima: 3 días. Responde JSON.",
		registryWrite(),
		mcp.WithNumber("recommendation_id", mcp.Required()),
		mcp.WithNumber("window_days", mcp.Required(), mcp.Description("Días medidos desde la ejecución (mínimo 3).")),
		mcp.WithObject("metrics_after", mcp.Required(), mcp.Description("Métricas después del cambio, con los mismos nombres que la línea base.")),
		mcp.WithString("primary_metric", mcp.Required(), mcp.Description("Métrica que decide el veredicto, ej. cpa o ctr. cpa, cpc, cpm, frequency y cost_per_* mejoran bajando.")),
	)
}

func logOutcomeHandler(svc *registryapp.Service) server.ToolHandlerFunc {
	const tool = "log_outcome"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := argID(req, "recommendation_id", true)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		after, err := argMetrics(req, "metrics_after")
		if err != nil {
			return jsonFail(tool, err), nil
		}
		o, err := svc.LogOutcome(ctx, id, registry.OutcomeInput{
			WindowDays: req.GetInt("window_days", 0), MetricsAfter: after, PrimaryMetric: req.GetString("primary_metric", ""),
		})
		if err != nil {
			return jsonFail(tool, err), nil
		}
		return jsonOK(toOutcomeDTO(o), ""), nil
	}
}
