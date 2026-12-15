package tiendanube

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

const checkoutJSON = `{"id":%d,"contact_name":"Ana","contact_email":"ana@example.com","contact_phone":"+54 11 5555",
"billing_address":"Calle 123","total":"29900.00","abandoned_checkout_url":"https://www.mashats.com.ar/checkout/v3/proxy/%d/tok",
"created_at":%q,"completed_at":%s,"was_notified":true,
"products":[{"product_id":291441693,"variant_id":1303769180,"name":"Aros Flor rojo","quantity":2,"price":"14950.00"}]}`

func checkout(id int64, created, completed string) string {
	return fmt.Sprintf(checkoutJSON, id, id, created, completed)
}

func TestListAbandonedCheckouts_PaginatesFiltersByDateAndSkipsDuplicates(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/123/checkouts" || r.URL.Query().Get("created_at_min") != "" {
			t.Errorf("url = %s", r.URL)
		}
		switch r.URL.Query().Get("page") {
		case "1":
			fmt.Fprintf(w, "[%s,%s]", checkout(1, "2026-12-15T00:22:45+00:00", "null"), checkout(2, "2026-12-10T10:00:00+0000", "null"))
		case "2":
			fmt.Fprintf(w, "[%s]", checkout(2, "2026-12-10T10:00:00+0000", "null")) // corrida de páginas
		case "3":
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"code":404,"message":"Not Found","description":"Last page is 2"}`)
		}
	})
	c.perPage = 1

	since := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	got, err := c.ListAbandonedCheckouts(context.Background(), since)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("carritos = %+v", got)
	}
	co := got[0]
	if co.ContactName != "Ana" || co.ContactEmail != "ana@example.com" || co.Total.Cents != 2990000 || !co.NotifiedByStore ||
		co.RecoveryURL != "https://www.mashats.com.ar/checkout/v3/proxy/1/tok" || co.Completed() {
		t.Fatalf("carrito = %+v", co)
	}
	if it := co.Items[0]; it.Name != "Aros Flor rojo" || it.Quantity != 2 || it.Price.Cents != 1495000 || it.ProductID != 291441693 {
		t.Fatalf("producto = %+v", it)
	}
	if !co.CreatedAt.Equal(time.Date(2026, 12, 15, 0, 22, 45, 0, time.UTC)) {
		t.Fatalf("fecha = %v", co.CreatedAt)
	}
}

func TestGetCheckout_ReadsCompletedAtInEveryShape(t *testing.T) {
	shapes := map[string]string{
		"texto":  `"2026-12-15T01:00:00+00:00"`,
		"objeto": `{"date":"2026-12-15 01:00:00.000000","timezone_type":3,"timezone":"UTC"}`,
	}
	for name, completed := range shapes {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/123/checkouts/7" {
				t.Errorf("url = %s", r.URL)
			}
			fmt.Fprint(w, checkout(7, "2026-12-14T10:00:00+00:00", completed))
		})
		co, err := c.GetCheckout(context.Background(), 7)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !co.Completed() || !co.CompletedAt.Equal(time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC)) {
			t.Fatalf("%s: completed_at = %v", name, co.CompletedAt)
		}
	}
}

func TestGetCheckout_NotFound(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"code":404,"message":"Not Found","description":"Checkout not found"}`)
	})
	if _, err := c.GetCheckout(context.Background(), 7); domain.KindOf(err) != domain.KindNotFound {
		t.Fatalf("err = %v", err)
	}
}

func TestAssignCoupon_PostsCouponIDAndMapsMissingScope(t *testing.T) {
	var body map[string]int64
	ok := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/123/checkouts/7/coupon" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("pedido = %s %s", r.Method, r.URL)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{}`)
	})
	if err := ok.AssignCoupon(context.Background(), 7, 55); err != nil {
		t.Fatal(err)
	}
	if body["coupon_id"] != 55 {
		t.Fatalf("cuerpo = %v", body)
	}

	denied := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"code":403,"message":"Forbidden","description":"Missing required scope: write_orders"}`)
	})
	if err := denied.AssignCoupon(context.Background(), 7, 55); domain.KindOf(err) != domain.KindUnauthorized {
		t.Fatalf("err = %v", err)
	}
}

func TestGetCheckout_ReadsPhotoVariantSubtotalAndShipping(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":5,"contact_email":"ana@example.com","subtotal":"34900.00","shipping_cost_customer":"13000.00",
"total":"47900.00","abandoned_checkout_url":"https://www.mashats.com.ar/checkout/v3/proxy/5/tok","created_at":"2026-12-15T14:02:30+00:00",
"completed_at":null,"products":[
 {"product_id":1,"name":"Gorro Roma","quantity":1,"price":"34900.00","variant_values":["M"," Visón "],"image":{"src":"//acdn.example/gorro.jpg"}},
 {"product_id":2,"name":"Aros","quantity":1,"price":"0","variant_values":[],"image":{"src":"javascript:alert(1)"}},
 {"product_id":3,"name":"Boina","quantity":1,"price":"0","image":null}]}`)
	})
	co, err := c.GetCheckout(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	if co.Subtotal.Cents != 3490000 || co.Shipping.Cents != 1300000 || co.Total.Cents != 4790000 {
		t.Fatalf("montos = %+v %+v %+v", co.Subtotal, co.Shipping, co.Total)
	}
	if it := co.Items[0]; it.Variant != "M / Visón" || it.ImageURL != "https://acdn.example/gorro.jpg" {
		t.Fatalf("gorro = %+v", it)
	}
	if co.Items[1].ImageURL != "" || co.Items[2].ImageURL != "" || co.Items[1].Variant != "" {
		t.Fatalf("una foto que no es https no pasa: %+v", co.Items[1:])
	}
}

func TestStoreLogo_AddsHTTPSToSchemelessURLs(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/123/store" || r.URL.Query().Get("fields") != "logo" {
			t.Errorf("url = %s", r.URL)
		}
		fmt.Fprint(w, `{"logo":"//cdn.example/logo.png?0"}`)
	})
	got, err := c.StoreLogo(context.Background())
	if err != nil || got != "https://cdn.example/logo.png?0" {
		t.Fatalf("logo = %q, err = %v", got, err)
	}
}
