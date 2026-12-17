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

// mailResultsTool muestra qué pasó con los mails que salieron (de carrito,
// post compra y de campaña), con lo que avisó Resend (DECISIONES.md #58 y
// #62). Sólo lectura.
func mailResultsTool(svc *mailresults.Service) server.ServerTool {
	return server.ServerTool{Tool: emailResultsTool(), Handler: emailResultsHandler(svc)}
}

func emailResultsTool() mcp.Tool {
	return newTool("get_email_results",
		fmt.Sprintf("Resultados de los mails que salieron en los últimos días, con lo que avisa Resend: cuándo se entregó, "+
			"aperturas, clics, rebote y queja de spam, más los totales y porcentajes sobre los enviados, en general y por tipo. "+
			"Cada mail dice su kind: carrito (recuperación, con recovery_email_id y checkout_id), post_compra (con order_number) "+
			"o campana (con campaign_id y version A/B; el asunto es el de la versión, sin el nombre). Para comparar mitades de "+
			"una campaña con ventas usá get_mail_campaigns. Sirve para medir qué asunto, oferta o cupón funciona y anotarlo como "+
			"aprendizaje. Las aperturas no son exactas (algunos programas de mail abren solos las imágenes o las bloquean). Una "+
			"queja o un rebote permanente ya dieron de baja la dirección. Hasta %d mails, del más nuevo al más viejo; truncated "+
			"avisa si hay más (filtrá por kind o achicá days). No escribe nada. Responde JSON {ok, data, error}.",
			mailresults.MaxResults),
		registryRead(),
		mcp.WithNumber("days", mcp.Description(fmt.Sprintf("Opcional: días hacia atrás desde hoy (1 a %d, por defecto %d).",
			mailresults.MaxDays, mailresults.DefaultDays))),
		mcp.WithString("kind", mcp.Enum(string(mailevent.KindCart), string(mailevent.KindPurchase), string(mailevent.KindCampaign)),
			mcp.Description("Opcional: sólo un tipo de mail.")),
	)
}

func emailResultsHandler(svc *mailresults.Service) server.ToolHandlerFunc {
	const tool = "get_email_results"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		days := req.GetFloat("days", 0)
		if days != math.Trunc(days) || days < 0 || days > mailresults.MaxDays {
			return jsonBadArg(fmt.Sprintf("days es un número entero de 1 a %d", mailresults.MaxDays)), nil
		}
		got, err := svc.Results(ctx, int(days), req.GetString("kind", ""))
		if err != nil {
			return jsonFail(tool, err), nil
		}
		return jsonOK(mailResultsData(got), ""), nil
	}
}

// mailTotals cuenta los resultados de un grupo de mails.
type mailTotals struct{ sent, delivered, opened, clicked, bounced, complained int }

func (t *mailTotals) add(r mailevent.Result) {
	t.sent++
	t.delivered += boolInt(!r.DeliveredAt.IsZero())
	t.opened += boolInt(r.Opens > 0)
	t.clicked += boolInt(r.Clicks > 0)
	t.bounced += boolInt(!r.BouncedAt.IsZero())
	t.complained += boolInt(!r.ComplainedAt.IsZero())
}

func (t mailTotals) data() map[string]any {
	return map[string]any{
		"sent": t.sent, "delivered": t.delivered, "opened": t.opened, "clicked": t.clicked, "bounced": t.bounced,
		"complained": t.complained, "open_rate_pct": ratePct(t.opened, t.sent), "click_rate_pct": ratePct(t.clicked, t.sent),
	}
}

func mailResultsData(rs []mailevent.Result) map[string]any {
	list := make([]map[string]any, 0, len(rs))
	var all mailTotals
	byKind := map[mailevent.MailKind]*mailTotals{}
	for _, r := range rs {
		list = append(list, mailResultRow(r))
		all.add(r)
		if byKind[r.Kind] == nil {
			byKind[r.Kind] = &mailTotals{}
		}
		byKind[r.Kind].add(r)
	}
	kinds := map[string]any{}
	for k, t := range byKind {
		kinds[string(k)] = t.data()
	}
	return map[string]any{"emails": list, "totals": all.data(), "totals_by_kind": kinds, "truncated": len(rs) >= mailresults.MaxResults}
}

func mailResultRow(r mailevent.Result) map[string]any {
	row := map[string]any{
		"kind": string(r.Kind), "mail_id": r.MailID, "subject": r.Subject, "coupon_code": r.CouponCode,
		"sent_at": timeText(r.SentAt), "delivered_at": timeText(r.DeliveredAt), "first_open_at": timeText(r.FirstOpenAt),
		"opens": r.Opens, "first_click_at": timeText(r.FirstClickAt), "clicks": r.Clicks,
		"bounced_at": timeText(r.BouncedAt), "bounce_type": r.BounceType, "complained_at": timeText(r.ComplainedAt),
	}
	switch r.Kind {
	case mailevent.KindCart:
		row["recovery_email_id"], row["checkout_id"] = r.MailID, r.CheckoutID
	case mailevent.KindPurchase:
		row["order_number"] = r.OrderNumber
	case mailevent.KindCampaign:
		row["campaign_id"], row["version"] = r.CampaignID, r.Version
	}
	return row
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
