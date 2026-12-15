package mcp

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/recoveryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// RecoveryLinks arma el link donde Franco aprueba un mail de recuperación.
type RecoveryLinks interface {
	RecoveryEmail(id int64) (url string, expires time.Time)
}

// recoveryTools son los carritos abandonados (DECISIONES.md #46): leer y
// proponer. Ninguna manda nada: el mail sale sólo cuando Franco lo aprueba.
func recoveryTools(svc *recoveryapp.Service, links RecoveryLinks) []server.ServerTool {
	return []server.ServerTool{
		{Tool: abandonedCheckoutsTool(), Handler: abandonedCheckoutsHandler(svc)},
		{Tool: proposeRecoveryEmailTool(), Handler: proposeRecoveryEmailHandler(svc, links)},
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
			"donde Franco lo revisa y lo aprueba con su código; recién ahí sale (con Resend). Escribí el asunto y el cuerpo "+
			"personalizados con el nombre, los productos que dejó y el link exacto para volver al carrito (abandoned_checkout_url "+
			"de tn_get_abandoned_checkouts): sin ese link se rechaza. Los montos van con la palabra pesos. El link de baja se agrega solo. "+
			"Un mail por carrito, nunca se reenvía. Responde JSON {ok, data, error}.",
		registryWrite(),
		mcp.WithNumber("checkout_id", mcp.Required(), mcp.Description("Id del carrito abandonado.")),
		mcp.WithString("subject", mcp.Required(), mcp.Description("Asunto, una línea, hasta 150 caracteres.")),
		mcp.WithString("body", mcp.Required(), mcp.Description("Cuerpo en texto plano, hasta 5000 caracteres. Tiene que incluir el link para volver al carrito.")),
		mcp.WithNumber("coupon_id", mcp.Description("Id de un cupón de Tiendanube, opcional. Se asigna al carrito justo antes de mandar.")),
	)
}

func proposeRecoveryEmailHandler(svc *recoveryapp.Service, links RecoveryLinks) server.ToolHandlerFunc {
	const tool = "propose_checkout_recovery_email"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		e, err := svc.Propose(ctx, recovery.Draft{
			CheckoutID: int64(req.GetInt("checkout_id", 0)),
			Subject:    req.GetString("subject", ""),
			Body:       req.GetString("body", ""),
			CouponID:   int64(req.GetInt("coupon_id", 0)),
		})
		if err != nil {
			return jsonFail(tool, err), nil
		}
		url, expires := links.RecoveryEmail(e.ID)
		return jsonOK(map[string]any{
			"email_id": e.ID, "status": string(e.Status), "checkout_id": e.CheckoutID, "to": e.To,
			"subject": e.Subject, "coupon_id": e.CouponID, "approval_url": url, "expires_at": expires.UTC().Format(time.RFC3339),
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

// pesosText escribe un monto como en Argentina, con la palabra pesos:
// 29.900 pesos, 1.234,50 pesos.
func pesosText(m domain.Money) string {
	cents := m.Cents
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	whole := strconv.FormatInt(cents/100, 10)
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	out := sign + b.String()
	if rest := cents % 100; rest != 0 {
		out += "," + strconv.FormatInt(rest/10, 10) + strconv.FormatInt(rest%10, 10)
	}
	return out + " pesos"
}
