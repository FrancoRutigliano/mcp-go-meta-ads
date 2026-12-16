package mcp

import (
	"context"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/recoveryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// RecoveryLinks arma los links donde Franco aprueba los mails de
// recuperación: de a uno o en lote.
type RecoveryLinks interface {
	RecoveryEmail(id int64) (url string, expires time.Time)
	RecoveryBatch(cutoff time.Time) (url string, expires time.Time)
}

// recoveryTools son los carritos abandonados (DECISIONES.md #46): leer y
// proponer. Ninguna manda nada: el mail sale sólo cuando Franco lo aprueba.
func recoveryTools(svc *recoveryapp.Service, links RecoveryLinks) []server.ServerTool {
	return []server.ServerTool{
		{Tool: abandonedCheckoutsTool(), Handler: abandonedCheckoutsHandler(svc)},
		{Tool: proposeRecoveryEmailTool(), Handler: proposeRecoveryEmailHandler(svc, links)},
		{Tool: recoveryBatchLinkTool(), Handler: recoveryBatchLinkHandler(svc, links)},
	}
}

func recoveryBatchLinkTool() mcp.Tool {
	return newTool("get_recovery_batch_link",
		"Arma un lote con todos los mails de recuperación pendientes (propuestos con propose_checkout_recovery_email y sin "+
			"vencer) y devuelve el link donde Franco los ve juntos, destilda los que no quiere y aprueba los tildados con UN solo "+
			"código. Entran sólo los propuestos hasta este momento (hasta 50); los que propongas después van en otro lote. Cada "+
			"mail se manda igual que uno suelto: se vuelve a leer el carrito y la baja, y el tope diario se revisa para el lote "+
			"entero antes de gastar el código. Usalo cuando propusiste varios mails (los de un día o de una campaña). "+
			"Responde JSON {ok, data, error}.",
		registryRead(),
	)
}

func recoveryBatchLinkHandler(svc *recoveryapp.Service, links RecoveryLinks) server.ToolHandlerFunc {
	const tool = "get_recovery_batch_link"
	return func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		cutoff, emails, err := svc.OpenBatch(ctx)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		list := make([]map[string]any, 0, len(emails))
		for _, e := range emails {
			list = append(list, map[string]any{"email_id": e.ID, "checkout_id": e.CheckoutID, "to": e.To, "subject": e.Subject,
				"checkout_total": pesosText(domain.Money{Cents: e.CheckoutTotal})})
		}
		url, expires := links.RecoveryBatch(cutoff)
		return jsonOK(map[string]any{
			"count": len(emails), "emails": list, "approval_url": url, "expires_at": expires.UTC().Format(time.RFC3339),
			"next_step": "Mandale el link a Franco. Con un solo código manda los que deje tildados; la página le muestra qué pasó con cada uno. No hay que llamar a nada más.",
		}, ""), nil
	}
}

func abandonedCheckoutsTool() mcp.Tool {
	return newTool("tn_get_abandoned_checkouts",
		"Carritos abandonados de Tiendanube de los últimos días (por defecto 7, máximo 30: la API no da más viejos). "+
			"Deja afuera los completados y los que no tienen mail. Devuelve un resumen (cantidad, monto total y promedio en pesos, "+
			"productos más abandonados) y, por carrito: id, nombre y mail del contacto, productos, total en pesos, link para volver "+
			"al carrito, fechas y si Tiendanube ya le mandó su mail automático. Sólo lectura. Responde JSON {ok, data, error}.",
		storeRead(),
		mcp.WithNumber("days", mcp.Description("Días hacia atrás, de 1 a 30. Por defecto 7.")),
	)
}

func abandonedCheckoutsHandler(svc *recoveryapp.Service) server.ToolHandlerFunc {
	const tool = "tn_get_abandoned_checkouts"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		got, err := svc.ListAbandoned(ctx, req.GetInt("days", 0))
		if err != nil {
			return jsonFail(tool, err), nil
		}
		carts := make([]abandonedCheckoutDTO, 0, len(got.Checkouts))
		for _, c := range got.Checkouts {
			carts = append(carts, toAbandonedCheckoutDTO(c))
		}
		return jsonOK(map[string]any{"days": got.Days, "summary": toAbandonedSummaryDTO(got.Summary), "checkouts": carts}, ""), nil
	}
}

func proposeRecoveryEmailTool() mcp.Tool {
	return newTool("propose_checkout_recovery_email",
		"Propone un mail para recuperar un carrito abandonado. NO manda nada: lo guarda como pendiente y devuelve el link "+
			"donde Franco lo revisa y lo aprueba con su código; recién ahí sale (con Resend). El servidor lo arma con el diseño de "+
			"la tienda: logo, saludo con el primer nombre (\"¿Te olvidaste de algo, Ana?\"), tu texto, cada producto con foto, "+
			"variante y precio, subtotal, envío y total en pesos, el botón \"Terminar mi compra\" con el link al carrito y el link "+
			"de baja. Vos escribís sólo el asunto y el texto: uno a tres párrafos cortos en texto plano, sin saludo (ya va arriba), "+
			"sin link y sin repetir la lista de productos. Si nombrás montos, con la palabra pesos. "+
			"Un mail por carrito, nunca se reenvía. Responde JSON {ok, data, error}.",
		registryWrite(),
		mcp.WithNumber("checkout_id", mcp.Required(), mcp.Description("Id del carrito abandonado.")),
		mcp.WithString("subject", mcp.Required(), mcp.Description("Asunto, una línea, hasta 150 caracteres.")),
		mcp.WithString("body", mcp.Required(), mcp.Description("Texto del mail en texto plano, hasta 5000 caracteres. Los párrafos se separan con una línea en blanco. Sin saludo ni link: los pone la plantilla.")),
		mcp.WithNumber("coupon_percent", mcp.Description("Opcional. 10 para darle un cupón de 10 % de descuento, sólo en carritos de "+
			"más de 100.000 pesos; 0 o vacío, sin cupón. No crea nada al proponer: cuando Franco aprueba, el servidor crea en "+
			"Tiendanube un cupón único de un solo uso con el nombre de la persona (MARIA10; si existe, MARIAG10), que vale 7 días, "+
			"lo aplica al carrito y lo muestra en el mail. No escribas el código en el texto: lo pone la plantilla.")),
	)
}

func proposeRecoveryEmailHandler(svc *recoveryapp.Service, links RecoveryLinks) server.ToolHandlerFunc {
	const tool = "propose_checkout_recovery_email"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		e, err := svc.Propose(ctx, recovery.Draft{
			CheckoutID:    int64(req.GetInt("checkout_id", 0)),
			Subject:       req.GetString("subject", ""),
			Body:          req.GetString("body", ""),
			CouponPercent: req.GetInt("coupon_percent", 0),
		})
		if err != nil {
			return jsonFail(tool, err), nil
		}
		url, expires := links.RecoveryEmail(e.ID)
		return jsonOK(map[string]any{
			"email_id": e.ID, "status": string(e.Status), "checkout_id": e.CheckoutID, "to": e.To,
			"subject": e.Subject, "coupon_percent": e.CouponPercent, "coupon_code_first_try": e.CouponCodePreview(), "approval_url": url, "expires_at": expires.UTC().Format(time.RFC3339),
			"next_step": "Mandale el link a Franco. El mail sale sólo cuando él lo aprueba con su código; no hay que llamar a nada más.",
		}, ""), nil
	}
}

type checkoutItemDTO struct {
	ProductID int64  `json:"product_id"`
	Name      string `json:"name"`
	Quantity  int    `json:"quantity"`
	Price     string `json:"price"`
}

type abandonedCheckoutDTO struct {
	ID              int64             `json:"id"`
	ContactName     string            `json:"contact_name"`
	ContactEmail    string            `json:"contact_email"`
	Products        []checkoutItemDTO `json:"products"`
	Total           string            `json:"total"`
	TotalPesos      float64           `json:"total_pesos"`
	RecoveryURL     string            `json:"abandoned_checkout_url"`
	CreatedAt       string            `json:"created_at"`
	CompletedAt     *string           `json:"completed_at"`
	NotifiedByStore bool              `json:"tiendanube_already_notified"`
}

func toAbandonedCheckoutDTO(c recovery.Checkout) abandonedCheckoutDTO {
	items := make([]checkoutItemDTO, 0, len(c.Items))
	for _, it := range c.Items {
		items = append(items, checkoutItemDTO{ProductID: it.ProductID, Name: it.Name, Quantity: it.Quantity, Price: pesosText(it.Price)})
	}
	out := abandonedCheckoutDTO{
		ID: c.ID, ContactName: c.ContactName, ContactEmail: c.ContactEmail, Products: items,
		Total: pesosText(c.Total), TotalPesos: c.Total.Pesos(), RecoveryURL: c.RecoveryURL,
		CreatedAt: c.CreatedAt.Format(time.RFC3339), NotifiedByStore: c.NotifiedByStore,
	}
	if c.CompletedAt != nil {
		s := c.CompletedAt.Format(time.RFC3339)
		out.CompletedAt = &s
	}
	return out
}

type productCountDTO struct {
	ProductID int64  `json:"product_id"`
	Name      string `json:"name"`
	Carts     int    `json:"carts"`
	Units     int    `json:"units"`
}

type abandonedSummaryDTO struct {
	Count       int               `json:"count"`
	Total       string            `json:"total"`
	TotalPesos  float64           `json:"total_pesos"`
	Average     string            `json:"average"`
	TopProducts []productCountDTO `json:"top_products"`
}

func toAbandonedSummaryDTO(s recovery.Summary) abandonedSummaryDTO {
	top := make([]productCountDTO, 0, len(s.TopProducts))
	for _, p := range s.TopProducts {
		top = append(top, productCountDTO{ProductID: p.ProductID, Name: p.Name, Carts: p.Carts, Units: p.Units})
	}
	return abandonedSummaryDTO{Count: s.Count, Total: pesosText(s.Total), TotalPesos: s.Total.Pesos(), Average: pesosText(s.Average), TopProducts: top}
}

// pesosText escribe un monto como en Argentina, con la palabra pesos.
func pesosText(m domain.Money) string { return m.PesosText() }
