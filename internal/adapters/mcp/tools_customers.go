package mcp

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/customerapp"
	"github.com/mashats/meta-ads-manager/internal/domain/customer"
)

// customerTools son las de la copia de clientes (DECISIONES.md #61).
func customerTools(svc *customerapp.Service) []server.ServerTool {
	return []server.ServerTool{{Tool: getCustomersTool(), Handler: getCustomersHandler(svc)}}
}

func getCustomersTool() mcp.Tool {
	return newTool("tn_get_customers",
		fmt.Sprintf("Los clientes de Tiendanube en grupos, con la copia que el servidor hace una vez por día a la madrugada. "+
			"Devuelve: last_sync (cuándo se copió y si salió bien; los datos son de last_good_sync), overview (total, "+
			"cuántos aceptan publicidad, compradores, recompradores, nunca compraron y por días desde la última compra) y "+
			"segment: cuántos cumplen el filtro, cuántos aceptan publicidad, cuánto gastaron en total y hasta %d ejemplos "+
			"(los que más gastaron) con id, primer nombre, compras, gasto y última compra. Nunca muestra mails: los usa "+
			"sólo el servidor al mandar. Sólo cuentan los pedidos pagados y no cancelados. Montos en pesos argentinos. "+
			"No escribe nada. Responde JSON {ok, data, error}.", customer.MaxExamples),
		registryRead(),
		mcp.WithNumber("min_orders", mcp.Description("Opcional: mínimo de compras pagadas (2 = recompradores).")),
		mcp.WithNumber("max_orders", mcp.Description("Opcional: máximo de compras pagadas (0 = nunca compraron).")),
		mcp.WithNumber("bought_within_days", mcp.Description(fmt.Sprintf("Opcional: compraron en los últimos N días (1 a %d).", customer.MaxDays))),
		mcp.WithNumber("not_bought_in_days", mcp.Description(fmt.Sprintf("Opcional: compraron alguna vez pero no en los últimos N días (1 a %d).", customer.MaxDays))),
		mcp.WithBoolean("only_marketing", mcp.Description("Opcional: sólo los que aceptan recibir publicidad (por defecto false).")),
		mcp.WithNumber("limit", mcp.Description(fmt.Sprintf("Opcional: ejemplos, 0 a %d (por defecto %d).", customer.MaxExamples, customer.DefaultExamples))),
	)
}

func getCustomersHandler(svc *customerapp.Service) server.ToolHandlerFunc {
	const tool = "tn_get_customers"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		f, msg := customerFilter(req)
		if msg != "" {
			return jsonBadArg(msg), nil
		}
		v, err := svc.Customers(ctx, f)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		return jsonOK(customerViewData(v), customerNote(v)), nil
	}
}

// customerFilter lee los argumentos opcionales; msg no vacío es un error.
func customerFilter(req mcp.CallToolRequest) (customer.Filter, string) {
	args := req.GetArguments()
	var f customer.Filter
	for _, p := range []struct {
		key string
		dst **int
	}{
		{"min_orders", &f.MinOrders}, {"max_orders", &f.MaxOrders},
		{"bought_within_days", &f.BoughtWithinDays}, {"not_bought_in_days", &f.NotBoughtInDays},
	} {
		raw, present := args[p.key]
		if !present || raw == nil {
			continue
		}
		n, ok := intArg(raw)
		if !ok {
			return customer.Filter{}, p.key + " tiene que ser un número entero"
		}
		*p.dst = &n
	}
	if raw, present := args["limit"]; present && raw != nil {
		n, ok := intArg(raw)
		if !ok {
			return customer.Filter{}, "limit tiene que ser un número entero"
		}
		f.Limit = n
	}
	if raw, present := args["only_marketing"]; present && raw != nil {
		b, ok := raw.(bool)
		if !ok {
			return customer.Filter{}, "only_marketing tiene que ser true o false"
		}
		f.OnlyMarketing = b
	}
	if err := f.Validate(); err != nil {
		return customer.Filter{}, err.Error()
	}
	return f, ""
}

// intArg acepta un número entero; del JSON llega como float64.
func intArg(raw any) (int, bool) {
	if n, ok := raw.(int); ok {
		raw = float64(n)
	}
	f, ok := raw.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) || math.Abs(f) > math.MaxInt32 {
		return 0, false
	}
	return int(f), true
}

func customerViewData(v customerapp.View) map[string]any {
	buckets := make([]map[string]any, 0, len(v.Overview.ByRecency))
	for _, b := range v.Overview.ByRecency {
		buckets = append(buckets, map[string]any{"label": b.Label, "customers": b.Customers, "with_marketing": b.WithMarketing})
	}
	examples := make([]map[string]any, 0, len(v.Segment.Examples))
	for _, e := range v.Segment.Examples {
		examples = append(examples, map[string]any{
			"customer_id": e.CustomerID, "first_name": e.FirstName, "paid_orders": e.PaidOrders,
			"spent": pesosText(e.Spent), "last_paid_at": optionalTime(e.LastPaidAt),
		})
	}
	return map[string]any{
		"last_sync": syncData(v.LastSync), "last_good_sync": syncData(v.LastGoodSync),
		"overview": map[string]any{
			"customers": v.Overview.Customers, "with_marketing": v.Overview.WithMarketing, "buyers": v.Overview.Buyers,
			"repeat_buyers": v.Overview.RepeatBuyers, "never_bought": v.Overview.NeverBought, "by_recency": buckets,
		},
		"segment": map[string]any{
			"customers": v.Segment.Customers, "with_marketing": v.Segment.WithMarketing,
			"spent": pesosText(v.Segment.Spent), "examples": examples,
		},
	}
}

func syncData(s *customer.Sync) any {
	if s == nil {
		return nil
	}
	return map[string]any{
		"started_at": s.StartedAt.UTC().Format(time.RFC3339), "finished_at": s.FinishedAt.UTC().Format(time.RFC3339),
		"ok": s.OK, "customers": s.Customers, "paid_orders": s.PaidOrders, "detail": s.Detail,
	}
}

// customerNote avisa cuando los datos no están al día.
func customerNote(v customerapp.View) string {
	switch {
	case v.LastGoodSync == nil:
		return "Todavía no hay copia de clientes: el servidor la hace sola apenas arranca y después cada madrugada."
	case v.LastSync != nil && !v.LastSync.OK:
		return "La última copia falló (ver last_sync.detail): los datos son de la última que salió bien. Se reintenta sola."
	}
	return ""
}
