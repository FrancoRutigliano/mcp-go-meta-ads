package mcp

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/mailresults"
	"github.com/mashats/meta-ads-manager/internal/domain/mailevent"
)

// mailResultsTool muestra qué pasó con los mails de recuperación que
// salieron, con lo que avisó Resend (DECISIONES.md #58). Sólo lectura.
func mailResultsTool(svc *mailresults.Service) server.ServerTool {
	return server.ServerTool{Tool: emailResultsTool(), Handler: emailResultsHandler(svc)}
}

func emailResultsTool() mcp.Tool {
	return newTool("get_email_results",
		fmt.Sprintf("Resultados de los mails de recuperación de carritos que salieron en los últimos días, con lo que avisa Resend: "+
			"cuándo se entregó, aperturas, clics, rebote y queja de spam, más los totales y los porcentajes sobre los enviados. "+
			"Sirve para medir qué asunto, oferta o cupón funciona y anotarlo como aprendizaje. Las aperturas no son exactas "+
			"(algunos programas de mail abren solos las imágenes o las bloquean). Una queja o un rebote permanente ya dieron de "+
			"baja la dirección. Hasta %d mails, del más nuevo al más viejo. No escribe nada. Responde JSON {ok, data, error}.",
			mailresults.MaxResults),
		registryRead(),
		mcp.WithNumber("days", mcp.Description(fmt.Sprintf("Opcional: días hacia atrás desde hoy (1 a %d, por defecto %d).",
			mailresults.MaxDays, mailresults.DefaultDays))),
	)
}

func emailResultsHandler(svc *mailresults.Service) server.ToolHandlerFunc {
	const tool = "get_email_results"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		days := req.GetFloat("days", 0)
		if days != math.Trunc(days) || days < 0 || days > mailresults.MaxDays {
			return jsonBadArg(fmt.Sprintf("days es un número entero de 1 a %d", mailresults.MaxDays)), nil
		}
		got, err := svc.Results(ctx, int(days))
		if err != nil {
			return jsonFail(tool, err), nil
		}
		return jsonOK(mailResultsData(got), ""), nil
	}
}

func mailResultsData(rs []mailevent.Result) map[string]any {
	list := make([]map[string]any, 0, len(rs))
	var delivered, opened, clicked, bounced, complained int
	for _, r := range rs {
		list = append(list, map[string]any{
			"recovery_email_id": r.RecoveryEmailID, "checkout_id": r.CheckoutID, "subject": r.Subject, "coupon_code": r.CouponCode,
			"sent_at": timeText(r.SentAt), "delivered_at": timeText(r.DeliveredAt), "first_open_at": timeText(r.FirstOpenAt),
			"opens": r.Opens, "first_click_at": timeText(r.FirstClickAt), "clicks": r.Clicks,
			"bounced_at": timeText(r.BouncedAt), "bounce_type": r.BounceType, "complained_at": timeText(r.ComplainedAt),
		})
		delivered += boolInt(!r.DeliveredAt.IsZero())
		opened += boolInt(r.Opens > 0)
		clicked += boolInt(r.Clicks > 0)
		bounced += boolInt(!r.BouncedAt.IsZero())
		complained += boolInt(!r.ComplainedAt.IsZero())
	}
	sent := len(rs)
	return map[string]any{
		"emails": list,
		"totals": map[string]any{
			"sent": sent, "delivered": delivered, "opened": opened, "clicked": clicked, "bounced": bounced, "complained": complained,
			"open_rate_pct": ratePct(opened, sent), "click_rate_pct": ratePct(clicked, sent),
		},
	}
}

// timeText es la fecha en UTC, o "" si no pasó.
func timeText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ratePct es part sobre total en porcentaje con un decimal; 0 sin enviados.
func ratePct(part, total int) float64 {
	if total == 0 {
		return 0
	}
	return math.Round(float64(part)*1000/float64(total)) / 10
}
