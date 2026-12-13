package tiendanube

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
)

const productJSON = `{"id":%d,"name":{"es":"Gorra %d"},"published":true,"canonical_url":"https://tienda/p",
"images":[{"src":"https://img/1.jpg"}],"categories":[{"name":{"es":"Gorras"}}],
"variants":[{"id":7,"sku":null,"values":[{"es":"Negro"}],"price":"58900.00","promotional_price":"49900.50","stock_management":true,"stock":3,"cost":null},
{"id":8,"sku":"AB","values":[],"price":"1000","promotional_price":null,"stock_management":false,"stock":null,"cost":"400.00"}]}`

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New("tok", "123", WithBaseURL(srv.URL), WithUserAgent("UA test"))
}

func TestListProductsPaginatesAndMaps(t *testing.T) {
	var calls int
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authentication") != "bearer tok" || r.Header.Get("User-Agent") != "UA test" {
			t.Errorf("headers = %v", r.Header)
		}
		if r.URL.Path != "/123/products" || r.URL.Query().Get("per_page") != "2" {
			t.Errorf("url = %s", r.URL)
		}
		switch r.URL.Query().Get("page") {
		case "1":
			fmt.Fprintf(w, "[%s,%s]", fmt.Sprintf(productJSON, 1, 1), fmt.Sprintf(productJSON, 2, 2))
		case "2":
			fmt.Fprintf(w, "[%s]", fmt.Sprintf(productJSON, 3, 3))
		default:
			t.Errorf("página de más")
		}
	})
	c.perPage = 2

	ps, err := c.ListProducts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 3 || calls != 2 {
		t.Fatalf("productos = %d, llamadas = %d", len(ps), calls)
	}
	p := ps[0]
	if p.Name != "Gorra 1" || p.Categories[0] != "Gorras" || p.ImageURL != "https://img/1.jpg" || !p.Published {
		t.Fatalf("producto = %+v", p)
	}
	v := p.Variants[0]
	if v.Price.Cents != 5890000 || v.PromotionalPrice.Cents != 4990050 || *v.Stock != 3 || v.Cost != nil || v.Values[0] != "Negro" {
		t.Fatalf("variante = %+v", v)
	}
	if p.Variants[1].Stock != nil || p.Variants[1].Cost.Cents != 40000 || p.Variants[1].SKU != "AB" {
		t.Fatalf("variante sin control de stock = %+v", p.Variants[1])
	}
}

func TestListProductsStopsOnLastPage404(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			fmt.Fprintf(w, "[%s,%s]", fmt.Sprintf(productJSON, 1, 1), fmt.Sprintf(productJSON, 2, 2))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"code":404,"message":"Not Found","description":"Last page is 1"}`)
	})
	c.perPage = 2
	ps, err := c.ListProducts(context.Background())
	if err != nil || len(ps) != 2 {
		t.Fatalf("ps = %d, err = %v", len(ps), err)
	}
}

func TestGetProduct(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/123/products/9" {
			fmt.Fprintf(w, productJSON, 9, 9)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"code":404,"message":"Not Found","description":"Product with such id does not exist"}`)
	})
	p, err := c.GetProduct(context.Background(), 9)
	if err != nil || p.ID != 9 {
		t.Fatalf("p = %+v, err = %v", p, err)
	}
	_, err = c.GetProduct(context.Background(), 5)
	if domain.KindOf(err) != domain.KindNotFound {
		t.Fatalf("kind = %v (%v)", domain.KindOf(err), err)
	}
}

func TestErrorKinds(t *testing.T) {
	cases := []struct {
		status int
		kind   domain.Kind
	}{
		{http.StatusUnauthorized, domain.KindUnauthorized},
		{http.StatusForbidden, domain.KindUnauthorized},
		{http.StatusTooManyRequests, domain.KindRateLimited},
		{http.StatusUnprocessableEntity, domain.KindInvalidInput},
		{http.StatusInternalServerError, domain.KindUpstream},
	}
	for _, tc := range cases {
		t.Run(strconv.Itoa(tc.status), func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				fmt.Fprint(w, `{"code":1,"message":"x","description":"token abc"}`)
			})
			_, err := c.GetProduct(context.Background(), 1)
			if domain.KindOf(err) != tc.kind {
				t.Fatalf("kind = %v, want %v", domain.KindOf(err), tc.kind)
			}
		})
	}
}

func TestBadJSONIsUpstream(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "no json") })
	if _, err := c.GetProduct(context.Background(), 1); domain.KindOf(err) != domain.KindUpstream {
		t.Fatalf("err = %v", err)
	}
}

func TestBadAmountIsUpstream(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":1,"name":{"es":"x"},"variants":[{"id":1,"price":"gratis"}]}`)
	})
	if _, err := c.GetProduct(context.Background(), 1); domain.KindOf(err) != domain.KindUpstream {
		t.Fatalf("err = %v", err)
	}
}

const orderJSON = `{"id":%d,"number":%d,"created_at":"2026-11-30T14:00:35+0000","status":"closed","payment_status":"paid",
"total":"18280.00","subtotal":"20000.00","discount":"1720.00","shipping_cost_customer":"0.00","gateway":"mercadopago",
"payment_details":{"method":"credit_card"},"landing_url":"https://www.mashats.com.ar/?fbclid=SECRETO",
"customer_visit":{"landing_page":"https://www.mashats.com.ar/?fbclid=SECRETO","utm_parameters":{"utm_campaign":null,"utm_source":null}},
"contact_email":"cliente@x.com","contact_name":"Cliente",
"products":[{"product_id":10,"variant_id":7,"name":"Gorra (Negro)","quantity":2,"price":"10000.00"}]}`

func TestListOrdersFiltersAndMaps(t *testing.T) {
	since := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	until := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/123/orders" || q.Get("created_at_min") != "2026-11-01T00:00:00Z" ||
			q.Get("created_at_max") != "2026-12-01T00:00:00Z" || q.Get("status") != "any" {
			t.Errorf("url = %s", r.URL)
		}
		fmt.Fprintf(w, "[%s]", fmt.Sprintf(orderJSON, 1, 100))
	})
	os, err := c.ListOrders(context.Background(), since, until, "any")
	if err != nil || len(os) != 1 {
		t.Fatalf("os = %d, err = %v", len(os), err)
	}
	o := os[0]
	if o.Total.Cents != 1828000 || o.Discount.Cents != 172000 || o.PaymentMethod != "credit_card" || o.Number != 100 {
		t.Fatalf("pedido = %+v", o)
	}
	if o.Origin != store.OriginMeta || o.LandingPage != "https://www.mashats.com.ar/" {
		t.Fatalf("origen = %q landing = %q", o.Origin, o.LandingPage)
	}
	if o.Items[0].Quantity != 2 || o.Items[0].Price.Cents != 1000000 || o.Items[0].ProductID != 10 {
		t.Fatalf("items = %+v", o.Items)
	}
	if !o.CreatedAt.Equal(time.Date(2026, 11, 30, 14, 0, 35, 0, time.UTC)) {
		t.Fatalf("fecha = %v", o.CreatedAt)
	}
}

func TestListOrdersStopsAtPageCap(t *testing.T) {
	var calls int
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprintf(w, "[%s]", fmt.Sprintf(orderJSON, calls, calls))
	})
	c.perPage, c.maxPages = 1, 3
	_, err := c.ListOrders(context.Background(), time.Now(), time.Now(), "any")
	if domain.KindOf(err) != domain.KindInvalidInput || calls != 3 {
		t.Fatalf("calls = %d, err = %v", calls, err)
	}
}

func TestListOrdersDeduplicatesAndExactCap(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("page") {
		case "1":
			fmt.Fprintf(w, "[%s]", fmt.Sprintf(orderJSON, 1, 1))
		case "2":
			fmt.Fprintf(w, "[%s]", fmt.Sprintf(orderJSON, 1, 1))
		default:
			fmt.Fprint(w, "[]")
		}
	})
	c.perPage, c.maxPages = 1, 3
	os, err := c.ListOrders(context.Background(), time.Now(), time.Now(), "any")
	if err != nil || len(os) != 1 {
		t.Fatalf("os = %d, err = %v", len(os), err)
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	var leaked bool
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = r.Header.Get("Authentication") != ""
	}))
	t.Cleanup(evil.Close)
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL, http.StatusFound)
	})
	if _, err := c.GetProduct(context.Background(), 1); domain.KindOf(err) != domain.KindUpstream || leaked {
		t.Fatalf("err = %v, filtrado = %v", err, leaked)
	}
}

func TestI18nFallback(t *testing.T) {
	if got := (i18n{"en": "Hat", "pt": "Chapéu"}).text(); got != "Chapéu" {
		t.Fatalf("text = %q", got)
	}
	if got := (i18n{"zz": "b", "aa": "a"}).text(); got != "a" {
		t.Fatalf("text = %q", got)
	}
}
