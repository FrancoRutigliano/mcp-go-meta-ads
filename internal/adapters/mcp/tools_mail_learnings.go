package mcp

import (
	"context"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/maillearnings"
	"github.com/mashats/meta-ads-manager/internal/domain/maillearning"
)

// mailLearningTools son las lecciones de los mails (DECISIONES.md #59).
func mailLearningTools(svc *maillearnings.Service) []server.ServerTool {
	return []server.ServerTool{
		{Tool: getMailLearningsTool(), Handler: getMailLearningsHandler(svc)},
		{Tool: upsertMailLearningTool(), Handler: upsertMailLearningHandler(svc)},
	}
}

var (
	mailVariableEnum = enumOf(maillearning.Variables)
	mailMetricEnum   = enumOf(maillearning.Metrics)
)

func getMailLearningsTool() mcp.Tool {
	return newTool("get_mail_learnings",
		"Lecciones aprendidas de los mails, activas, de mayor a menor confianza: qué asunto, oferta, segmento, imagen, "+
			"texto u horario funcionó y con qué métrica (aperturas, clics o ventas). Consultalas antes de proponer un mail. "+
			"Son aparte de get_learnings, que es de anuncios. Responde JSON {ok, data, error}.",
		registryRead(),
		mcp.WithString("variable", mcp.Enum(mailVariableEnum...), mcp.Description("Opcional: sólo esta variable.")),
		mcp.WithString("metric", mcp.Enum(mailMetricEnum...), mcp.Description("Opcional: sólo esta métrica.")),
		mcp.WithNumber("min_confidence", mcp.Description("Opcional: confianza mínima, de 0 a 1.")),
	)
}

func getMailLearningsHandler(svc *maillearnings.Service) server.ToolHandlerFunc {
	const tool = "get_mail_learnings"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		list, err := svc.List(ctx, maillearning.Variable(req.GetString("variable", "")),
			maillearning.Metric(req.GetString("metric", "")), req.GetFloat("min_confidence", 0))
		if err != nil {
			return jsonFail(tool, err), nil
		}
		out := make([]mailLearningDTO, 0, len(list))
		for _, l := range list {
			out = append(out, toMailLearningDTO(l))
		}
		return jsonOK(out, ""), nil
	}
}

func upsertMailLearningTool() mcp.Tool {
	return newTool("upsert_mail_learning",
		"Sin id, crea una lección de mails; con id, le suma evidencia: recalcula el efecto promedio y, si la prueba nueva "+
			"va en sentido contrario, cuenta una contradicción (con dos, la lección se descarta). Una variable por lección. "+
			"La evidencia son ids de mails de recuperación que salieron (recovery_email_id de get_email_results) y/o ids de "+
			"campañas A/B que mandaron mails (get_mail_campaigns); va al menos uno. Cada mail o campaña cuenta como una prueba. "+
			"Para ventas, medilas con los pedidos reales de Tiendanube (las campañas ya las traen en get_mail_campaigns). Escribe sólo en la base, no manda nada. Responde JSON {ok, data, error}.",
		registryWrite(),
		mcp.WithNumber("id", mcp.Description("Id de la lección a la que se suma evidencia. Omitir para crear.")),
		mcp.WithString("variable", mcp.Enum(mailVariableEnum...), mcp.Description("Lo que cambió entre los mails. Obligatoria al crear.")),
		mcp.WithString("metric", mcp.Enum(mailMetricEnum...), mcp.Description("Lo que se midió. Obligatoria al crear.")),
		mcp.WithString("statement", mcp.Description("La lección en una frase (hasta 500 caracteres). Obligatoria al crear.")),
		mcp.WithArray("evidence_email_ids", mcp.WithNumberItems(), mcp.Description("Ids de los mails de recuperación que la respaldan.")),
		mcp.WithArray("evidence_campaign_ids", mcp.WithNumberItems(), mcp.Description("Ids de las campañas de mail que la respaldan.")),
		mcp.WithNumber("effect_pct", mcp.Required(), mcp.Description("Efecto % de la evidencia nueva sobre la métrica (negativo si empeoró).")),
		mcp.WithNumber("confidence", mcp.Required(), mcp.Description("Confianza de 0 a 1.")),
	)
}

func upsertMailLearningHandler(svc *maillearnings.Service) server.ToolHandlerFunc {
	const tool = "upsert_mail_learning"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := argID(req, "id", false)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		ids, err := argOptionalIDs(req, "evidence_email_ids")
		if err != nil {
			return jsonFail(tool, err), nil
		}
		campaignIDs, err := argOptionalIDs(req, "evidence_campaign_ids")
		if err != nil {
			return jsonFail(tool, err), nil
		}
		effect, err := argNumber(req, "effect_pct")
		if err != nil {
			return jsonFail(tool, err), nil
		}
		confidence, err := argNumber(req, "confidence")
		if err != nil {
			return jsonFail(tool, err), nil
		}
		l, err := svc.Upsert(ctx, maillearnings.Input{
			ID: id, Variable: maillearning.Variable(req.GetString("variable", "")), Metric: maillearning.Metric(req.GetString("metric", "")),
			Statement: req.GetString("statement", ""), EvidenceEmailIDs: ids, EvidenceCampaignIDs: campaignIDs,
			EffectPct: effect, Confidence: confidence,
		})
		if err != nil {
			return jsonFail(tool, err), nil
		}
		return jsonOK(toMailLearningDTO(l), ""), nil
	}
}

type mailLearningDTO struct {
	ID                  int64     `json:"id"`
	Variable            string    `json:"variable"`
	Metric              string    `json:"metric"`
	Statement           string    `json:"statement"`
	EvidenceEmailIDs    []int64   `json:"evidence_email_ids"`
	EvidenceCampaignIDs []int64   `json:"evidence_campaign_ids"`
	EffectPctAvg        float64   `json:"effect_pct_avg"`
	NTests              int       `json:"n_tests"`
	Confidence          float64   `json:"confidence"`
	Contradictions      int       `json:"contradictions"`
	Status              string    `json:"status"`
	LastUpdated         time.Time `json:"last_updated"`
}

func toMailLearningDTO(l maillearning.Learning) mailLearningDTO {
	return mailLearningDTO{ID: l.ID, Variable: string(l.Variable), Metric: string(l.Metric), Statement: l.Statement,
		EvidenceEmailIDs: l.EvidenceEmailIDs, EvidenceCampaignIDs: l.EvidenceCampaignIDs, EffectPctAvg: l.EffectPctAvg, NTests: l.NTests, Confidence: l.Confidence,
		Contradictions: l.Contradictions, Status: string(l.Status), LastUpdated: l.LastUpdated}
}

// enumOf pasa una lista de valores con tipo a los textos del enum de la tool.
func enumOf[T ~string](values []T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}
