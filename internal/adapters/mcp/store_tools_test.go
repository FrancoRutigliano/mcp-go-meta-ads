package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/storeapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
)

type fakeStoreReader struct {
	products []store.Product
	orders   []store.Order
	err      error
}

func (f fakeStoreReader) ListProducts(context.Context) ([]store.Product, error) {
	return f.products, f.err
}

func (f fakeStoreReader) GetProduct(_ context.Context, id int64) (store.Product, error) {
	for _, p := range f.products {
		if p.ID == id {
			return p, nil
		}
	}
	return store.Product{}, domain.NewError(domain.KindNotFound, "test", errors.New("no existe"))
}

func (f fakeStoreReader) ListOrders(context.Context, time.Time, time.Time, string) ([]store.Order, error) {
	return f.orders, f.err
}

func storeHandlers(t *testing.T, r storeapp.Reader) map[string]server.ToolHandlerFunc {
	t.Helper()
	loc, _ := time.LoadLocation("America/Argentina/Buenos_Aires")
	svc := storeapp.New(r, loc, func() time.Time { return time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC) })
	out := map[string]server.ToolHandlerFunc{}
	for _, st := range storeTools(svc) {
		out[st.Tool.Name] = st.Handler
	}
	return out
}

func sampleStore() fakeStoreReader {
	two, zero := 2, 0
	cost := domain.MoneyFromPesos(400)
	promo := domain.MoneyFromPesos(900)
	return fakeStoreReader{
		products: []store.Product{
			{ID: 1, Name: "Gorra", Categories: []string{"Gorras"}, URL: "https://t/g", ImageURL: "https://i/g.jpg",
				Variants: []store.Variant{{ID: 7, Values: []string{"Negro"}, Price: domain.MoneyFromPesos(1000), PromotionalPrice: &promo, Stock: &two, Cost: &cost}}},
			{ID: 2, Name: "Piluso", Variants: []store.Variant{{ID: 8, Price: domain.MoneyFromPesos(500), Stock: &zero}}},
		},
		orders: []store.Order{
			{ID: 5, Number: 100, CreatedAt: time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC), Status: "closed", PaymentStatus: "paid",
				Total: domain.MoneyFromPesos(2000), Origin: store.OriginMeta, LandingPage: "https://t/",
				Items: []store.OrderItem{{ProductID: 1, VariantID: 7, Name: "Gorra", Quantity: 2, Price: domain.MoneyFromPesos(1000)}}},
		},
	}
}

func TestStoreToolsAreReadOnly(t *testing.T) {
	svc := storeapp.New(sampleStore(), time.UTC, time.Now)
	for _, st := range storeTools(svc) {
		a := st.Tool.Annotations
		if a.ReadOnlyHint == nil || !*a.ReadOnlyHint || !strings.HasPrefix(st.Tool.Name, "tn_") {
			t.Fatalf("%s no es de sólo lectura", st.Tool.Name)
		}
	}
}

func TestTnGetProducts(t *testing.T) {
	h := storeHandlers(t, sampleStore())
	env, _ := callTool(t, h["tn_get_products"], map[string]any{"in_stock_only": true})
	if !env.OK {
		t.Fatalf("error = %+v", env.Error)
	}
	var data struct {
		Count    int `json:"count"`
		Products []struct {
			ID       int64 `json:"id"`
			InStock  bool  `json:"in_stock"`
			Variants []struct {
				Price            float64  `json:"price"`
				PromotionalPrice *float64 `json:"promotional_price"`
				Stock            *int     `json:"stock"`
			} `json:"variants"`
		} `json:"products"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data.Count != 1 || data.Products[0].ID != 1 || !data.Products[0].InStock {
		t.Fatalf("data = %+v", data)
	}
	v := data.Products[0].Variants[0]
	if v.Price != 1000 || *v.PromotionalPrice != 900 || *v.Stock != 2 {
		t.Fatalf("variante = %+v", v)
	}
}

func TestTnGetProduct(t *testing.T) {
	h := storeHandlers(t, sampleStore())
	env, _ := callTool(t, h["tn_get_product"], map[string]any{"product_id": float64(2)})
	if !env.OK || !strings.Contains(string(env.Data), `"in_stock":false`) {
		t.Fatalf("env = %+v %s", env.Error, env.Data)
	}
	env, res := callTool(t, h["tn_get_product"], map[string]any{"product_id": float64(9)})
	if env.OK || env.Error.Code != "not_found" || !res.IsError {
		t.Fatalf("no encontrado: %+v", env.Error)
	}
	env, _ = callTool(t, h["tn_get_product"], map[string]any{})
	if env.OK || env.Error.Code != "invalid_input" {
		t.Fatalf("sin id: %+v", env.Error)
	}
}

func TestTnGetOrders(t *testing.T) {
	h := storeHandlers(t, sampleStore())
	env, _ := callTool(t, h["tn_get_orders"], map[string]any{"since": "2026-11-01", "until": "2026-11-30"})
	if !env.OK {
		t.Fatalf("error = %+v", env.Error)
	}
	s := string(env.Data)
	for _, want := range []string{`"count":1`, `"origin":"meta"`, `"total":2000`, `"quantity":2`, `"is_sale":true`} {
		if !strings.Contains(s, want) {
			t.Fatalf("falta %s en %s", want, s)
		}
	}
	env, _ = callTool(t, h["tn_get_orders"], map[string]any{"since": "2026-11-30", "until": "2026-11-01"})
	if env.OK || env.Error.Code != "invalid_input" {
		t.Fatalf("rango invertido: %+v", env.Error)
	}
}

func TestTnGetSalesSummary(t *testing.T) {
	h := storeHandlers(t, sampleStore())
	env, _ := callTool(t, h["tn_get_sales_summary"], map[string]any{"since": "2026-11-01", "until": "2026-11-30"})
	if !env.OK {
		t.Fatalf("error = %+v", env.Error)
	}
	s := string(env.Data)
	for _, want := range []string{`"revenue":2000`, `"orders":1`, `"avg_ticket":2000`, `"meta_orders":1`, `"top_by_units"`, `"units":2`} {
		if !strings.Contains(s, want) {
			t.Fatalf("falta %s en %s", want, s)
		}
	}
	bad := sampleStore()
	bad.err = domain.NewError(domain.KindUpstream, "test", errors.New("caída"))
	env, _ = callTool(t, storeHandlers(t, bad)["tn_get_sales_summary"], map[string]any{"since": "2026-11-01", "until": "2026-11-30"})
	if env.OK || env.Error.Code != "upstream_error" {
		t.Fatalf("caída: %+v", env.Error)
	}
}

func TestTnGetProductCosts(t *testing.T) {
	h := storeHandlers(t, sampleStore())
	env, _ := callTool(t, h["tn_get_product_costs"], map[string]any{})
	if !env.OK {
		t.Fatalf("error = %+v", env.Error)
	}
	s := string(env.Data)
	if !strings.Contains(s, `"cost":400`) || !strings.Contains(s, `"cost":null`) || !strings.Contains(s, `"missing":1`) {
		t.Fatalf("costos = %s", s)
	}
}

func TestStoreWebhooksAnswerOKWithoutAuth(t *testing.T) {
	router := NewRouter(RouterConfig{
		Endpoint:   "/mcp",
		MCPHandler: http.NotFoundHandler(),
		Auth:       AuthConfig{StaticToken: "secreto"},
	})
	for _, topic := range []string{"store-redact", "customers-redact", "customers-data-request"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/webhooks/tiendanube/"+topic, strings.NewReader(`{"store_id":1}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d", topic, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/webhooks/tiendanube/store-redact", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/webhooks/tiendanube/otro", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("tema desconocido = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("el endpoint MCP tiene que seguir protegido: %d", rec.Code)
	}
}
