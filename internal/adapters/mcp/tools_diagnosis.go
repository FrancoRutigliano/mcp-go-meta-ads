package mcp

import (
	"context"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app"
)

// diagnosisHandler construye el handler de get_account_diagnosis.
func diagnosisHandler(uc *app.GetAccountDiagnosis) server.ToolHandlerFunc {
	return func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		d, err := uc.Execute(ctx)
		if err != nil {
			return jsonFailES("get_account_diagnosis", err), nil
		}
		return jsonOK(toDiagnosisDTO(d), ""), nil
	}
}

// diagnosisTool define el esquema de get_account_diagnosis.
func diagnosisTool() mcp.Tool {
	return mcp.NewTool("get_account_diagnosis",
		mcp.WithDescription("Revisa si hay trabas de configuración que limitan el alcance de la cuenta publicitaria: cuenta bloqueada o con deuda, límite de gasto alcanzado o cerca, campañas todas pausadas (y desde cuándo), anuncios rechazados o con problemas, conjuntos activos con aprendizaje limitado y errores de entrega que marca Meta. Muestra también los últimos cambios hechos en la cuenta (quién, qué y cuándo) de las últimas dos semanas. Es el primer paso cuando 'no funciona nada'."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
	)
}
