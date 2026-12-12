package mcp

import (
	"context"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

func getLearningsTool() mcp.Tool {
	return newTool("get_learnings",
		"Devuelve las lecciones aprendidas activas, de mayor a menor confianza. Consultalas antes de recomendar. Responde JSON.",
		registryRead(),
		mcp.WithString("variable", mcp.Enum("audience", "copy", "creative", "voice", "budget", "status")),
		mcp.WithNumber("min_confidence", mcp.Description("Confianza mínima, de 0 a 1.")),
	)
}

func getLearningsHandler(svc *registryapp.Service) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		list, err := svc.GetLearnings(ctx, registry.Variable(req.GetString("variable", "")), req.GetFloat("min_confidence", 0))
		if err != nil {
			return jsonFail("get_learnings", err), nil
		}
		out := make([]learningDTO, 0, len(list))
		for _, l := range list {
			out = append(out, toLearningDTO(l))
		}
		return jsonOK(out, ""), nil
	}
}

func upsertLearningTool() mcp.Tool {
	return newTool("upsert_learning",
		"Sin id, crea una lección. Con id, le suma evidencia: recalcula el efecto promedio y, si la prueba nueva va en sentido contrario, cuenta una contradicción; con dos contradicciones la lección se descarta. Responde JSON.",
		registryWrite(),
		mcp.WithNumber("id", mcp.Description("Id de la lección a actualizar. Omitir para crear.")),
		mcp.WithString("variable", mcp.Enum("audience", "copy", "creative", "voice", "budget", "status"), mcp.Description("Obligatoria al crear.")),
		mcp.WithString("statement", mcp.Description("La lección en una frase. Obligatoria al crear.")),
		mcp.WithArray("evidence_ids", mcp.Required(), mcp.WithNumberItems(), mcp.Description("Ids de las recomendaciones medidas que la respaldan.")),
		mcp.WithNumber("effect_pct", mcp.Required(), mcp.Description("Efecto % de la evidencia nueva.")),
		mcp.WithNumber("confidence", mcp.Required(), mcp.Description("Confianza de 0 a 1.")),
	)
}

func upsertLearningHandler(svc *registryapp.Service) server.ToolHandlerFunc {
	const tool = "upsert_learning"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := argID(req, "id", false)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		ids, err := argIDs(req, "evidence_ids")
		if err != nil {
			return jsonFail(tool, err), nil
		}
		l, err := svc.UpsertLearning(ctx, registryapp.UpsertLearningInput{
			ID: id, Variable: registry.Variable(req.GetString("variable", "")), Statement: req.GetString("statement", ""),
			EvidenceIDs: ids, EffectPct: req.GetFloat("effect_pct", 0), Confidence: req.GetFloat("confidence", -1),
		})
		if err != nil {
			return jsonFail(tool, err), nil
		}
		return jsonOK(toLearningDTO(l), ""), nil
	}
}

func setAdStateTool() mcp.Tool {
	return newTool("set_ad_state",
		"Cambia el estado de un anuncio en el ciclo (learning, evaluating, winner, adjusting, replace, paused) y guarda el historial. No cambia nada en Meta. Responde JSON.",
		registryWrite(),
		mcp.WithString("ad_id", mcp.Required()),
		mcp.WithString("state", mcp.Required(), mcp.Enum("learning", "evaluating", "winner", "adjusting", "replace", "paused")),
		mcp.WithString("reason", mcp.Required(), mcp.Description("Por qué cambia.")),
	)
}

func setAdStateHandler(svc *registryapp.Service) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		s, err := svc.SetAdState(ctx, req.GetString("ad_id", ""), registry.AdState(req.GetString("state", "")), req.GetString("reason", ""))
		if err != nil {
			return jsonFail("set_ad_state", err), nil
		}
		return jsonOK(toAdStateDTO(s), ""), nil
	}
}

func getAdStatesTool() mcp.Tool {
	return newTool("get_ad_states",
		"Devuelve el estado actual de cada anuncio, desde cuándo y el gasto desde el último cambio de estado. Responde JSON.",
		registryRead())
}

func getAdStatesHandler(svc *registryapp.Service) server.ToolHandlerFunc {
	return func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		list, err := svc.GetAdStates(ctx)
		if err != nil {
			return jsonFail("get_ad_states", err), nil
		}
		out := make([]adStateDTO, 0, len(list))
		for _, s := range list {
			out = append(out, toAdStateDTO(s))
		}
		return jsonOK(out, ""), nil
	}
}

func getSpendGuardTool() mcp.Tool {
	return newTool("get_spend_guard",
		"Devuelve el gasto de hoy, el tope diario, cuánto queda y si el freno de emergencia está activo. cap_set=false significa que no hay tope fijado: ninguna ejecución que gaste plata va a pasar. Responde JSON.",
		registryRead())
}

func getSpendGuardHandler(svc *registryapp.Service) server.ToolHandlerFunc {
	return func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		g, found, err := svc.PeekSpendGuard(ctx)
		if err != nil {
			return jsonFail("get_spend_guard", err), nil
		}
		return jsonOK(toSpendDTO(g, found), ""), nil
	}
}

func setDailyCapTool() mcp.Tool {
	return newTool("set_daily_cap",
		"Fija el tope de gasto diario desde hoy, en la moneda de la cuenta. Sólo Franco: exige una prueba verificable (proof); si no se puede verificar, responde approval_unverified. Responde JSON.",
		registryWrite(),
		mcp.WithNumber("amount", mcp.Required(), mcp.Description("Tope diario, mayor a cero.")),
		mcp.WithString("approved_by", mcp.Required()),
		mcp.WithString("proof", mcp.Description("Prueba de la aprobación de Franco.")),
	)
}

func setDailyCapHandler(svc *registryapp.Service) server.ToolHandlerFunc {
	const tool = "set_daily_cap"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		amount, err := argMoney(req, "amount")
		if err != nil {
			return jsonFail(tool, err), nil
		}
		if amount == nil {
			amount = &domain.Money{}
		}
		g, err := svc.SetDailyCap(ctx, *amount, req.GetString("approved_by", ""), req.GetString("proof", ""))
		if err != nil {
			return jsonFail(tool, err), nil
		}
		return jsonOK(toSpendDTO(g, true), ""), nil
	}
}
