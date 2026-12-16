package mcp

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/purchasemailapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
)

// PurchaseLinks arma los links donde Franco activa o apaga el mail post compra.
type PurchaseLinks interface {
	PurchaseTemplate(id int64) (string, time.Time)
	PurchaseStop(id int64) (string, time.Time)
}

// errNoActivePurchaseMail: se pidió apagar sin una plantilla activa.
var errNoActivePurchaseMail = errors.New("el mail post compra no está activo: no hay nada que apagar")

// purchaseMailTools son las del mail post compra (DECISIONES.md #60).
func purchaseMailTools(svc *purchasemailapp.Service, links PurchaseLinks) []server.ServerTool {
	return []server.ServerTool{
		{Tool: proposePurchaseMailTool(), Handler: proposePurchaseMailHandler(svc, links)},
		{Tool: getPurchaseMailTool(), Handler: getPurchaseMailHandler(svc)},
		{Tool: purchaseStopLinkTool(), Handler: purchaseStopLinkHandler(svc, links)},
	}
}

func proposePurchaseMailTool() mcp.Tool {
	return newTool("propose_post_purchase_mail",
		fmt.Sprintf("Propone la plantilla del mail post compra. NO manda nada: la guarda como pendiente y devuelve el link "+
			"donde Franco la revisa con un pedido de ejemplo y la activa con su código. Desde que la activa, el servidor le "+
			"manda el mail solo a cada pedido pagado (revisa cada 15 minutos), uno por pedido, si la persona aceptó recibir "+
			"novedades y no se dio de baja, hasta el tope diario. Cada mail lleva un cupón único de %d %% para la próxima "+
			"compra, con el nombre de la persona (MARIA10), de un solo uso y por %d días, que se crea en Tiendanube al salir. "+
			"El servidor lo arma con el diseño de la tienda: logo, \"¡Gracias por tu compra, María!\", tu texto, el cupón, "+
			"el pedido con fotos y total, el botón \"Volver a la tienda\" y el link de baja. Vos escribís sólo el asunto y el "+
			"texto, el mismo para todos: uno a tres párrafos cortos, sin saludo, sin link, sin el código del cupón y sin nombrar "+
			"productos (cada pedido es distinto). Si ya hay una activa, la nueva la reemplaza cuando Franco la apruebe. "+
			"Responde JSON {ok, data, error}.", purchasemail.CouponPercent, purchasemail.CouponValidDays),
		registryWrite(),
		mcp.WithString("subject", mcp.Required(), mcp.Description("Asunto, una línea, hasta 150 caracteres.")),
		mcp.WithString("body", mcp.Required(), mcp.Description("Texto del mail en texto plano, hasta 5000 caracteres. Los párrafos se separan con una línea en blanco.")),
	)
}

func proposePurchaseMailHandler(svc *purchasemailapp.Service, links PurchaseLinks) server.ToolHandlerFunc {
	const tool = "propose_post_purchase_mail"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		t, err := svc.Propose(ctx, req.GetString("subject", ""), req.GetString("body", ""))
		if err != nil {
			return jsonFail(tool, err), nil
		}
		url, expires := links.PurchaseTemplate(t.ID)
		return jsonOK(map[string]any{
			"template_id": t.ID, "subject": t.Subject, "status": string(t.Status),
			"approval_url": url, "expires_at": expires.UTC().Format(time.RFC3339),
			"next_step": "Mandale el link a Franco. Cuando la active con su código, las compras pagadas desde ese momento reciben el mail solas.",
		}, ""), nil
	}
}

func getPurchaseMailTool() mcp.Tool {
	return newTool("get_post_purchase_mail",
		fmt.Sprintf("Cómo viene el mail post compra: la plantilla activa (o null si está apagado), cuántos salieron hoy y el "+
			"tope diario, y los últimos mails: número de pedido, estado (sent, uncertain, skipped, failed, sending), motivo si "+
			"no salió, código del cupón y fechas. stuck_mail_ids son los que quedaron colgados en sending. Hasta %d mails, del más nuevo al más viejo. No escribe nada. "+
			"Responde JSON {ok, data, error}.", purchasemailapp.MaxRecent),
		registryRead(),
		mcp.WithNumber("limit", mcp.Description(fmt.Sprintf("Opcional: cuántos mails (1 a %d, por defecto 20).", purchasemailapp.MaxRecent))),
	)
}

func getPurchaseMailHandler(svc *purchasemailapp.Service) server.ToolHandlerFunc {
	const (
		tool         = "get_post_purchase_mail"
		defaultLimit = 20
	)
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		limit := req.GetFloat("limit", defaultLimit)
		if limit != math.Trunc(limit) || limit < 1 || limit > purchasemailapp.MaxRecent {
			return jsonBadArg(fmt.Sprintf("limit es un número entero de 1 a %d", purchasemailapp.MaxRecent)), nil
		}
		ov, err := svc.Status(ctx, int(limit))
		if err != nil {
			return jsonFail(tool, err), nil
		}
		return jsonOK(purchaseOverviewData(ov), ""), nil
	}
}

func purchaseOverviewData(ov purchasemailapp.Overview) map[string]any {
	var active any
	if t := ov.Active; t != nil {
		active = map[string]any{"template_id": t.ID, "subject": t.Subject, "body": t.Body, "approved_at": optionalTime(t.ApprovedAt)}
	}
	mails := make([]map[string]any, 0, len(ov.Recent))
	for _, m := range ov.Recent {
		mails = append(mails, map[string]any{
			"mail_id": m.ID, "order_id": m.OrderID, "order_number": m.OrderNumber, "template_id": m.TemplateID,
			"status": string(m.Status), "detail": m.Detail, "coupon_code": m.CouponCode,
			"order_total": pesosText(domain.Money{Cents: m.Total}), "created_at": m.CreatedAt.UTC().Format(time.RFC3339),
			"sent_at": optionalTime(m.SentAt),
		})
	}
	out := map[string]any{"active": active, "sent_today": ov.SentToday, "daily_cap": ov.DailyCap, "mails": mails,
		"stuck_mail_ids": ov.Stuck}
	if len(ov.Stuck) > 0 {
		out["note"] = "Hay mails colgados en sending (se cortó el servidor mientras salían): no se sabe si llegaron. " +
			"Avisale a Franco para que revise en Resend y borre el cupón en Tiendanube si no salió."
	}
	return out
}

func purchaseStopLinkTool() mcp.Tool {
	return newTool("get_post_purchase_stop_link",
		"Devuelve el link donde Franco apaga el mail post compra con su código. No apaga nada: hasta que Franco lo confirme "+
			"en la página, las compras siguen recibiendo el mail. Los cupones que ya salieron siguen valiendo. "+
			"Responde JSON {ok, data, error}.",
		registryRead(),
	)
}

func purchaseStopLinkHandler(svc *purchasemailapp.Service, links PurchaseLinks) server.ToolHandlerFunc {
	const tool = "get_post_purchase_stop_link"
	return func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		ov, err := svc.Status(ctx, 1)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		if ov.Active == nil {
			return jsonFail(tool, domain.NewError(domain.KindInvalidInput, tool, errNoActivePurchaseMail)), nil
		}
		url, expires := links.PurchaseStop(ov.Active.ID)
		return jsonOK(map[string]any{
			"template_id": ov.Active.ID, "stop_url": url, "expires_at": expires.UTC().Format(time.RFC3339),
			"next_step": "Mandale el link a Franco: con su código apaga el mail post compra (template " + strconv.FormatInt(ov.Active.ID, 10) + ").",
		}, ""), nil
	}
}

func optionalTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
