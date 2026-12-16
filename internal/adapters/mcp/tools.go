package mcp

import (
	"context"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

const dateLayout = "2006-01-02"

// campaignsHandler construye el handler de la tool get_campaigns.
func campaignsHandler(lc *app.ListCampaigns) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		status := req.GetString("status", "active")
		limit := req.GetInt("limit", 0)
		onlyActive := status != "all"

		campaigns, err := lc.Execute(ctx, onlyActive, limit)
		if err != nil {
			// Error semántico → mensaje en español. El detalle técnico se loguea
			// del lado del servidor, separado del mensaje (Constitución V y VII).
			return jsonFailES("get_campaigns", err), nil
		}

		effectiveLimit := limit
		if effectiveLimit <= 0 {
			effectiveLimit = app.DefaultCampaignLimit
		}
		return jsonOK(map[string]any{
			"count": len(campaigns), "truncated": len(campaigns) >= effectiveLimit,
			"campaigns": toCampaignDTOs(campaigns),
		}, ""), nil
	}
}

// insightsHandler construye el handler de la tool get_campaigns_insights.
func insightsHandler(gi *app.GetInsights) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		campaignID := req.GetString("campaign_id", "")
		since := req.GetString("since", "")
		until := req.GetString("until", "")

		rng, ok := parseOptionalRange(since, until)
		if !ok {
			return jsonBadArg(badRangeMessage), nil
		}

		insights, applied, err := gi.Execute(ctx, campaignID, rng)
		if err != nil {
			return jsonFailES("get_campaigns_insights", err), nil
		}
		return jsonOK(map[string]any{"period": toPeriodDTO(applied), "campaigns": toInsightDTOs(insights)}, ""), nil
	}
}

// proposeCampaignStatusHandler construye el handler de propose_campaign_status.
// Es el paso SIN efecto (Principio II): calcula el cambio y devuelve un id.
func proposeCampaignStatusHandler(uc *app.ProposeCampaignStatus) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		campaignID := req.GetString("campaign_id", "")
		action := domain.CampaignAction(req.GetString("action", ""))

		p, err := uc.Execute(ctx, campaignID, action)
		if err != nil {
			return jsonFailES("propose_campaign_status", err), nil
		}
		return jsonProposal(p, statusDetail(p), formatProposal(p)), nil
	}
}

// budgetsHandler construye el handler de la tool get_budgets (sólo lectura).
func budgetsHandler(uc *app.GetBudgets) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		ov, err := uc.Execute(ctx, req.GetString("campaign_id", ""))
		if err != nil {
			return jsonFailES("get_budgets", err), nil
		}
		return jsonOK(toBudgetsDTO(ov), ""), nil
	}
}

// proposeBudgetHandler construye el handler de propose_budget. Es el paso SIN
// efecto: calcula el cambio de presupuesto y devuelve un id para confirmarlo.
func proposeBudgetHandler(uc *app.ProposeBudget) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		change, ok := parseBudgetChange(req)
		if !ok {
			return jsonBadArg("Indicá una sola cosa: el nuevo presupuesto en pesos (amount_ars) o el ajuste en porcentaje (percent_change)."), nil
		}

		bp, err := uc.Execute(ctx, app.BudgetRequest{
			CampaignID: req.GetString("campaign_id", ""),
			AdSetID:    req.GetString("adset_id", ""),
			Change:     change,
		})
		if err != nil {
			return jsonFailES("propose_budget", err), nil
		}
		return jsonProposal(bp.Proposal, budgetDetail(bp), formatBudgetProposal(bp)), nil
	}
}

// parseBudgetChange traduce los parámetros de la tool a un cambio del dominio.
// Devuelve ok=false sólo si no se indicó ninguna de las dos formas; la
// combinación inválida se deja pasar para que el dominio la rechace con su
// mensaje propio.
func parseBudgetChange(req mcp.CallToolRequest) (domain.BudgetChange, bool) {
	var change domain.BudgetChange

	if raw := req.GetFloat("amount_ars", 0); raw != 0 {
		m := domain.MoneyFromPesos(raw)
		change.Amount = &m
	}
	if raw := req.GetFloat("percent_change", 0); raw != 0 {
		p := raw
		change.Percent = &p
	}

	return change, change.Amount != nil || change.Percent != nil
}

// confirmActionHandler construye el handler de confirm_action. Es el ÚNICO paso
// de escritura, y sólo aplica propuestas existentes (Principio II).
func confirmActionHandler(uc *app.ConfirmProposal) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		proposalID := req.GetString("proposal_id", "")
		confirmedBy := req.GetString("confirmed_by", "")
		recommendationID := int64(req.GetInt("recommendation_id", 0))

		p, err := uc.Execute(ctx, proposalID, recommendationID, confirmedBy)
		if err != nil {
			return jsonFailMsg("confirm_action", err, confirmErrorMessage(err)), nil
		}
		return jsonOK(toConfirmationDTO(p), ""), nil
	}
}

// adPerformanceHandler construye el handler de la tool get_ad_performance.
func adPerformanceHandler(uc *app.GetAdPerformance) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		campaignID := req.GetString("campaign_id", "")
		limit := req.GetInt("limit", 0)
		since := req.GetString("since", "")
		until := req.GetString("until", "")

		rng, ok := parseOptionalRange(since, until)
		if !ok {
			return jsonBadArg(badRangeMessage), nil
		}

		reports, applied, err := uc.Execute(ctx, campaignID, rng, limit)
		if err != nil {
			return jsonFailES("get_ad_performance", err), nil
		}
		return jsonOK(map[string]any{"period": toPeriodDTO(applied), "ads": toAdReportDTOs(reports)}, ""), nil
	}
}

// funnelHandler construye el handler de la tool get_conversion_funnel.
func funnelHandler(uc *app.GetFunnel) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		campaignID := req.GetString("campaign_id", "")
		since := req.GetString("since", "")
		until := req.GetString("until", "")

		rng, ok := parseOptionalRange(since, until)
		if !ok {
			return jsonBadArg(badRangeMessage), nil
		}

		funnels, applied, err := uc.Execute(ctx, campaignID, rng)
		if err != nil {
			return jsonFailES("get_conversion_funnel", err), nil
		}
		return jsonOK(map[string]any{"period": toPeriodDTO(applied), "campaigns": toFunnelDTOs(funnels)}, ""), nil
	}
}

// audienceHandler construye el handler de la tool get_audience_breakdown.
func audienceHandler(uc *app.GetAudienceBreakdown) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		campaignID := req.GetString("campaign_id", "")
		dim := domain.BreakdownDimension(req.GetString("dimension", ""))
		since := req.GetString("since", "")
		until := req.GetString("until", "")

		rng, ok := parseOptionalRange(since, until)
		if !ok {
			return jsonBadArg(badRangeMessage), nil
		}

		br, applied, err := uc.Execute(ctx, campaignID, dim, rng)
		if err != nil {
			return jsonFailES("get_audience_breakdown", err), nil
		}
		return jsonOK(map[string]any{"period": toPeriodDTO(applied), "dimension": string(br.Dimension), "segments": toSegmentDTOs(br.Segments)}, ""), nil
	}
}

// parseOptionalRange interpreta las fechas opcionales. Devuelve (nil, true)
// cuando no se pasó ninguna (se usará el default). Devuelve (nil, false) si el
// par está incompleto o mal formado.
func parseOptionalRange(since, until string) (*domain.DateRange, bool) {
	if since == "" && until == "" {
		return nil, true
	}
	if since == "" || until == "" {
		return nil, false
	}
	s, err1 := time.Parse(dateLayout, since)
	u, err2 := time.Parse(dateLayout, until)
	if err1 != nil || err2 != nil {
		return nil, false
	}
	return &domain.DateRange{Since: s, Until: u}, true
}

// campaignsTool define el esquema de la tool get_campaigns.
func campaignsTool() mcp.Tool {
	return mcp.NewTool("get_campaigns",
		mcp.WithDescription("Lista las campañas de la cuenta publicitaria de Meta. Por defecto sólo las activas."),
		// Es de solo lectura: no modifica nada (Constitución, solo lectura).
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithString("status",
			mcp.Description("Filtro de estado: 'active' (sólo activas, por defecto) o 'all' (todas)."),
			mcp.Enum("active", "all"),
		),
		mcp.WithNumber("limit",
			mcp.Description("Cantidad máxima de campañas a devolver. Por defecto 50."),
		),
	)
}

// insightsTool define el esquema de la tool get_campaigns_insights.
func insightsTool() mcp.Tool {
	return mcp.NewTool("get_campaigns_insights",
		mcp.WithDescription("Devuelve el rendimiento (gasto, impresiones, clics, alcance, CTR, CPC, clics salientes y reproducciones completas) de las campañas para un período. Cada campaña se evalúa según su objetivo: las de ventas por ROAS y CPA; las de tráfico por costo por clic en enlace; las de reconocimiento, interacción o clientes potenciales por entrega y CPM. Si no se indica período, usa los últimos 30 días."),
		// Es de solo lectura: no modifica nada (Constitución, solo lectura).
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithString("campaign_id",
			mcp.Description("ID de una campaña específica. Si se omite, devuelve todas las campañas de la cuenta."),
		),
		mcp.WithString("since",
			mcp.Description("Fecha de inicio del período en formato AAAA-MM-DD. Opcional (junto con 'until')."),
		),
		mcp.WithString("until",
			mcp.Description("Fecha de fin del período en formato AAAA-MM-DD. Opcional (junto con 'since')."),
		),
	)
}

// proposeCampaignStatusTool define el esquema de propose_campaign_status.
func proposeCampaignStatusTool() mcp.Tool {
	return mcp.NewTool("propose_campaign_status",
		mcp.WithDescription("Paso 1 de 2 (SIN efecto): propone pausar o activar una campaña y devuelve un proposal_id. NO cambia nada en Meta; para aplicar el cambio hay que confirmar con la tool confirm_action."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithString("campaign_id",
			mcp.Required(),
			mcp.Description("ID de la campaña a pausar o activar."),
		),
		mcp.WithString("action",
			mcp.Required(),
			mcp.Description("Acción a proponer: 'pause' (pausar) o 'activate' (activar)."),
			mcp.Enum("pause", "activate"),
		),
	)
}

// budgetsTool define el esquema de la tool get_budgets.
func budgetsTool() mcp.Tool {
	return mcp.NewTool("get_budgets",
		mcp.WithDescription("Muestra el presupuesto vigente de una campaña: si lo administra la campaña o si está repartido entre sus conjuntos de anuncios, cuánto tiene cada uno y cuánto gasto diario hay comprometido. No cambia nada. Conviene usarla antes de propose_budget para saber dónde aplicar el cambio."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithString("campaign_id",
			mcp.Required(),
			mcp.Description("ID de la campaña a consultar."),
		),
	)
}

// proposeBudgetTool define el esquema de propose_budget. Como propose_*, no
// tiene efecto: sólo calcula el cambio.
func proposeBudgetTool() mcp.Tool {
	return mcp.NewTool("propose_budget",
		mcp.WithDescription("Paso 1 de 2 (SIN efecto): propone cambiar el presupuesto de una campaña o de un conjunto de anuncios, y devuelve un proposal_id. NO cambia nada en Meta; para aplicarlo hay que confirmar con la tool confirm_action. Para mover plata de una campaña a otra, usar esta tool dos veces (una para bajar, otra para subir), cada una con su confirmación."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithString("campaign_id",
			mcp.Required(),
			mcp.Description("ID de la campaña. Siempre obligatorio, incluso cuando se ajusta un conjunto de anuncios."),
		),
		mcp.WithString("adset_id",
			mcp.Description("ID del conjunto de anuncios a ajustar. Sólo si el presupuesto se administra a nivel conjunto; si se omite, se ajusta el presupuesto de la campaña."),
		),
		mcp.WithNumber("amount_ars",
			mcp.Description("Nuevo presupuesto en pesos argentinos (ej: 5000 para $5.000 por día). Excluyente con percent_change."),
		),
		mcp.WithNumber("percent_change",
			mcp.Description("Ajuste porcentual sobre el presupuesto actual: 30 sube un 30%, -50 lo baja a la mitad. Excluyente con amount_ars."),
		),
	)
}

// confirmActionTool define el esquema de confirm_action. Es DESTRUCTIVA: aplica
// un cambio real e irreversible sobre la cuenta.
func confirmActionTool() mcp.Tool {
	return mcp.NewTool("confirm_action",
		mcp.WithDescription("Paso 2 de 2 (APLICA el cambio): ejecuta una propuesta creada antes con una tool propose_*. Requiere el proposal_id del paso propose y el recommendation_id de una recomendación aprobada por Franco. Sólo ejecuta si el cambio es exactamente el aprobado (mismo objeto, tipo y monto), cambia una sola variable y no supera el tope de gasto diario. Con el freno de emergencia activo sólo pasan pausar y bajar presupuesto. Cada aprobación sirve una sola vez. Afecta la cuenta de forma real e irreversible."),
		mcp.WithReadOnlyHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(true),
		mcp.WithIdempotentHintAnnotation(false),
		mcp.WithOpenWorldHintAnnotation(true),
		mcp.WithString("proposal_id",
			mcp.Required(),
			mcp.Description("El proposal_id devuelto por el paso propose."),
		),
		mcp.WithNumber("recommendation_id",
			mcp.Required(),
			mcp.Description("El id de la recomendación aprobada (log_recommendation, y Franco la aprueba en el link de get_approval_link) que corresponde a este cambio."),
		),
		mcp.WithString("confirmed_by",
			mcp.Description("Quién confirma el cambio (queda registrado en la auditoría). Opcional."),
		),
	)
}

// adPerformanceTool define el esquema de la tool get_ad_performance.
func adPerformanceTool() mcp.Tool {
	return mcp.NewTool("get_ad_performance",
		mcp.WithDescription("Lista el rendimiento por anuncio (creativo), ordenado de mejor a peor por ROAS, con ROAS, CPA, compras, facturación, CTR de enlace, frecuencia y los diagnósticos de relevancia de Meta (calidad, interacción y conversión frente a la competencia). Sirve para ver qué anuncio funciona y cuál no. Si no se indica período, usa los últimos 30 días."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithString("campaign_id",
			mcp.Description("ID de una campaña específica. Si se omite, lista anuncios de toda la cuenta."),
		),
		mcp.WithNumber("limit",
			mcp.Description("Cantidad máxima de anuncios a devolver. Por defecto 25."),
		),
		mcp.WithString("since",
			mcp.Description("Fecha de inicio del período en formato AAAA-MM-DD. Opcional (junto con 'until')."),
		),
		mcp.WithString("until",
			mcp.Description("Fecha de fin del período en formato AAAA-MM-DD. Opcional (junto con 'since')."),
		),
	)
}

// funnelTool define el esquema de la tool get_conversion_funnel.
func funnelTool() mcp.Tool {
	return mcp.NewTool("get_conversion_funnel",
		mcp.WithDescription("Muestra el embudo de conversión (impresiones → clics → vistas de página → carrito → inicio de pago → compras) y resalta en qué paso se cae la gente. Sirve para responder \"¿por qué no vende?\". Si no se indica período, usa los últimos 30 días."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithString("campaign_id",
			mcp.Description("ID de una campaña específica. Si se omite, arma el embudo a nivel de toda la cuenta."),
		),
		mcp.WithString("since",
			mcp.Description("Fecha de inicio del período en formato AAAA-MM-DD. Opcional (junto con 'until')."),
		),
		mcp.WithString("until",
			mcp.Description("Fecha de fin del período en formato AAAA-MM-DD. Opcional (junto con 'since')."),
		),
	)
}

// audienceTool define el esquema de la tool get_audience_breakdown.
func audienceTool() mcp.Tool {
	return mcp.NewTool("get_audience_breakdown",
		mcp.WithDescription("Desglosa el rendimiento (ROAS, CPA, compras, facturación, CTR de enlace, frecuencia) por una dimensión de audiencia: edad, género, región, plataforma o posición del anuncio. Si no se indica período, usa los últimos 30 días."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithString("dimension",
			mcp.Required(),
			mcp.Description("Dimensión por la que segmentar."),
			mcp.Enum("age", "gender", "region", "publisher_platform", "platform_position"),
		),
		mcp.WithString("campaign_id",
			mcp.Description("ID de una campaña específica. Si se omite, desglosa a nivel de toda la cuenta."),
		),
		mcp.WithString("since",
			mcp.Description("Fecha de inicio del período en formato AAAA-MM-DD. Opcional (junto con 'until')."),
		),
		mcp.WithString("until",
			mcp.Description("Fecha de fin del período en formato AAAA-MM-DD. Opcional (junto con 'since')."),
		),
	)
}
