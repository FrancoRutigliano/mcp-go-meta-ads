package mcp

import (
	"context"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/storeapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
)

// storeTools devuelve las herramientas de Tiendanube (sección 5.3). Todas son de
// sólo lectura: ninguna cambia la tienda.
func storeTools(svc *storeapp.Service) []server.ServerTool {
	return []server.ServerTool{
		{Tool: tnProductsTool(), Handler: tnProductsHandler(svc)},
		{Tool: tnProductTool(), Handler: tnProductHandler(svc)},
		{Tool: tnOrdersTool(), Handler: tnOrdersHandler(svc)},
		{Tool: tnSalesSummaryTool(), Handler: tnSalesSummaryHandler(svc)},
		{Tool: tnProductCostsTool(), Handler: tnProductCostsHandler(svc)},
	}
}

// storeRead: lee un sistema externo (la tienda) sin modificarlo.
func storeRead() []mcp.ToolOption {
	return []mcp.ToolOption{mcp.WithReadOnlyHintAnnotation(true), mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true), mcp.WithOpenWorldHintAnnotation(true)}
}

var (
	sinceParam = mcp.WithString("since", mcp.Required(), mcp.Description("Primer día, AAAA-MM-DD, hora de Buenos Aires. Incluido."))
	untilParam = mcp.WithString("until", mcp.Required(), mcp.Description("Último día, AAAA-MM-DD. Incluido. Máximo 366 días de período."))
)

func tnProductsTool() mcp.Tool {
	return newTool("tn_get_products",
		"Catálogo de Tiendanube: id, nombre, categorías, precio, precio promocional y stock por variante, imagen y URL. Stock null = la tienda no controla stock (siempre disponible). Se cachea 15 minutos. Sólo lectura. Responde JSON {ok, data, error}.",
		storeRead(),
		mcp.WithString("category", mcp.Description("Filtra por nombre de categoría exacto, sin distinguir mayúsculas.")),
		mcp.WithBoolean("in_stock_only", mcp.Description("Sólo productos con alguna variante con stock.")),
	)
}

func tnProductsHandler(svc *storeapp.Service) server.ToolHandlerFunc {
	const tool = "tn_get_products"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		ps, err := svc.Products(ctx, req.GetString("category", ""), req.GetBool("in_stock_only", false))
		if err != nil {
			return jsonFail(tool, err), nil
		}
		out := make([]productDTO, 0, len(ps))
		for _, p := range ps {
			out = append(out, toProductDTO(p))
		}
		return jsonOK(map[string]any{"count": len(out), "products": out}, ""), nil
	}
}

func tnProductTool() mcp.Tool {
	return newTool("tn_get_product",
		"Detalle de un producto de Tiendanube, leído en el momento (sin caché): variantes, precios, stock y costo cargado. Sólo lectura. Responde JSON {ok, data, error}.",
		storeRead(),
		mcp.WithNumber("product_id", mcp.Required(), mcp.Description("Id del producto en Tiendanube.")),
	)
}

func tnProductHandler(svc *storeapp.Service) server.ToolHandlerFunc {
	const tool = "tn_get_product"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := argID(req, "product_id", true)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		p, err := svc.Product(ctx, id)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		return jsonOK(toProductDTO(p), ""), nil
	}
}

func tnOrdersTool() mcp.Tool {
	return newTool("tn_get_orders",
		"Pedidos de Tiendanube del período: productos, cantidades, montos, envío, medio de pago, página de entrada y origen (meta si vino de un clic en Facebook o Instagram). No incluye datos personales del cliente. is_sale = pagado y no cancelado. Sólo lectura. Responde JSON {ok, data, error}.",
		storeRead(), sinceParam, untilParam,
		mcp.WithString("status", mcp.Enum("any", "open", "closed", "cancelled"), mcp.Description("Estado del pedido. Por defecto any.")),
	)
}

func tnOrdersHandler(svc *storeapp.Service) server.ToolHandlerFunc {
	const tool = "tn_get_orders"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		os, err := svc.Orders(ctx, req.GetString("since", ""), req.GetString("until", ""), req.GetString("status", ""))
		if err != nil {
			return jsonFail(tool, err), nil
		}
		out := make([]orderDTO, 0, len(os))
		for _, o := range os {
			out = append(out, toOrderDTO(o))
		}
		return jsonOK(map[string]any{"count": len(out), "orders": out}, ""), nil
	}
}

func tnSalesSummaryTool() mcp.Tool {
	return newTool("tn_get_sales_summary",
		"Ventas reales de Tiendanube en el período (pedidos pagados y no cancelados): facturación, pedidos, ticket promedio, cuántas ventas vinieron de Meta según la página de entrada y top 10 productos por unidades y por facturación. Usar esto, no las compras que informa Meta, para decidir. Sólo lectura. Responde JSON {ok, data, error}.",
		storeRead(), sinceParam, untilParam,
	)
}

func tnSalesSummaryHandler(svc *storeapp.Service) server.ToolHandlerFunc {
	const tool = "tn_get_sales_summary"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		s, err := svc.SalesSummary(ctx, req.GetString("since", ""), req.GetString("until", ""))
		if err != nil {
			return jsonFail(tool, err), nil
		}
		return jsonOK(toSummaryDTO(s), ""), nil
	}
}

func tnProductCostsTool() mcp.Tool {
	return newTool("tn_get_product_costs",
		"Costo de cada variante cargado en Tiendanube, junto a su precio. cost null = no está cargado; missing cuenta cuántas faltan. Sólo lectura. Responde JSON {ok, data, error}.",
		storeRead(),
	)
}

func tnProductCostsHandler(svc *storeapp.Service) server.ToolHandlerFunc {
	const tool = "tn_get_product_costs"
	return func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		costs, err := svc.ProductCosts(ctx)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		out := make([]costDTO, 0, len(costs))
		missing := 0
		for _, c := range costs {
			if c.Cost == nil {
				missing++
			}
			out = append(out, costDTO{ProductID: c.ProductID, Product: c.Product, VariantID: c.VariantID,
				Values: c.Values, Price: c.Price.Pesos(), Cost: pesosPtr(c.Cost)})
		}
		return jsonOK(map[string]any{"count": len(out), "missing": missing, "costs": out}, ""), nil
	}
}

// --- DTOs: montos en pesos ---

type variantDTO struct {
	ID               int64    `json:"id"`
	SKU              string   `json:"sku,omitempty"`
	Values           []string `json:"values,omitempty"`
	Price            float64  `json:"price"`
	PromotionalPrice *float64 `json:"promotional_price"`
	Stock            *int     `json:"stock"`
	Cost             *float64 `json:"cost"`
}

type productDTO struct {
	ID         int64        `json:"id"`
	Name       string       `json:"name"`
	Categories []string     `json:"categories"`
	Published  bool         `json:"published"`
	InStock    bool         `json:"in_stock"`
	URL        string       `json:"url"`
	ImageURL   string       `json:"image_url"`
	Variants   []variantDTO `json:"variants"`
}

func pesosPtr(m *domain.Money) *float64 {
	if m == nil {
		return nil
	}
	p := m.Pesos()
	return &p
}

func toProductDTO(p store.Product) productDTO {
	d := productDTO{ID: p.ID, Name: p.Name, Categories: p.Categories, Published: p.Published, InStock: p.InStock(),
		URL: p.URL, ImageURL: p.ImageURL, Variants: make([]variantDTO, 0, len(p.Variants))}
	for _, v := range p.Variants {
		d.Variants = append(d.Variants, variantDTO{ID: v.ID, SKU: v.SKU, Values: v.Values, Price: v.Price.Pesos(),
			PromotionalPrice: pesosPtr(v.PromotionalPrice), Stock: v.Stock, Cost: pesosPtr(v.Cost)})
	}
	return d
}

type orderItemDTO struct {
	ProductID int64   `json:"product_id"`
	VariantID int64   `json:"variant_id"`
	Name      string  `json:"name"`
	Quantity  int     `json:"quantity"`
	Price     float64 `json:"price"`
}

type orderDTO struct {
	ID            int64             `json:"id"`
	Number        int64             `json:"number"`
	CreatedAt     string            `json:"created_at"`
	Status        string            `json:"status"`
	PaymentStatus string            `json:"payment_status"`
	IsSale        bool              `json:"is_sale"`
	Total         float64           `json:"total"`
	Subtotal      float64           `json:"subtotal"`
	Discount      float64           `json:"discount"`
	ShippingCost  float64           `json:"shipping_cost"`
	Gateway       string            `json:"gateway"`
	PaymentMethod string            `json:"payment_method"`
	Origin        string            `json:"origin"`
	LandingPage   string            `json:"landing_page"`
	UTM           map[string]string `json:"utm,omitempty"`
	Items         []orderItemDTO    `json:"items"`
}

func toOrderDTO(o store.Order) orderDTO {
	d := orderDTO{ID: o.ID, Number: o.Number, CreatedAt: o.CreatedAt.Format(time.RFC3339), Status: o.Status,
		PaymentStatus: o.PaymentStatus, IsSale: o.IsSale(), Total: o.Total.Pesos(), Subtotal: o.Subtotal.Pesos(),
		Discount: o.Discount.Pesos(), ShippingCost: o.ShippingCost.Pesos(), Gateway: o.Gateway,
		PaymentMethod: o.PaymentMethod, Origin: o.Origin, LandingPage: o.LandingPage, UTM: o.UTM,
		Items: make([]orderItemDTO, 0, len(o.Items))}
	for _, it := range o.Items {
		d.Items = append(d.Items, orderItemDTO{ProductID: it.ProductID, VariantID: it.VariantID, Name: it.Name,
			Quantity: it.Quantity, Price: it.Price.Pesos()})
	}
	return d
}

type productSalesDTO struct {
	ProductID int64   `json:"product_id"`
	Name      string  `json:"name"`
	Units     int     `json:"units"`
	Revenue   float64 `json:"revenue"`
}

type summaryDTO struct {
	Revenue        float64           `json:"revenue"`
	Orders         int               `json:"orders"`
	AvgTicket      float64           `json:"avg_ticket"`
	ExcludedOrders int               `json:"excluded_orders"`
	MetaOrders     int               `json:"meta_orders"`
	MetaRevenue    float64           `json:"meta_revenue"`
	TopByUnits     []productSalesDTO `json:"top_by_units"`
	TopByRevenue   []productSalesDTO `json:"top_by_revenue"`
}

func toSalesDTOs(ps []store.ProductSales) []productSalesDTO {
	out := make([]productSalesDTO, 0, len(ps))
	for _, p := range ps {
		out = append(out, productSalesDTO{ProductID: p.ProductID, Name: p.Name, Units: p.Units, Revenue: p.Revenue.Pesos()})
	}
	return out
}

func toSummaryDTO(s store.Summary) summaryDTO {
	return summaryDTO{Revenue: s.Revenue.Pesos(), Orders: s.Orders, AvgTicket: s.AvgTicket.Pesos(),
		ExcludedOrders: s.ExcludedOrders, MetaOrders: s.MetaOrders, MetaRevenue: s.MetaRevenue.Pesos(),
		TopByUnits: toSalesDTOs(s.TopByUnits), TopByRevenue: toSalesDTOs(s.TopByRevenue)}
}

type costDTO struct {
	ProductID int64    `json:"product_id"`
	Product   string   `json:"product"`
	VariantID int64    `json:"variant_id"`
	Values    []string `json:"values,omitempty"`
	Price     float64  `json:"price"`
	Cost      *float64 `json:"cost"`
}
