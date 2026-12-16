package tiendanube

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

const paidOrderJSON = `{"id":%d,"number":%d,"status":"open","contact_email":" Maria@Mail.com ","contact_name":"María Gómez","payment_status":"%s",
"paid_at":"2026-12-16T14:00:35+0000","total":"58900.50","customer":{"accepts_marketing":%t,"billing_address":"no se lee"},
"products":[{"product_id":10,"variant_id":7,"name":"Boina (Negro)","quantity":2,"price":"29450.25","variant_values":["Negro"],
"image":{"src":"//cdn.tienda/boina.jpg"}},{"product_id":11,"name":"Gorra","quantity":1,"price":"0","image":null}]}`

func TestListPaidOrdersFiltersAndMaps(t *testing.T) {
	since := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/123/orders" || q.Get("created_at_min") != "2026-12-13T00:00:00Z" || q.Get("payment_status") != "paid" {
			t.Errorf("url = %s", r.URL)
		}
		if q.Get("page") != "1" {
			fmt.Fprint(w, "[]")
			return
		}
		cancelled := strings.Replace(fmt.Sprintf(paidOrderJSON, 3, 102, "paid", true), `"status":"open"`, `"status":"cancelled"`, 1)
		fmt.Fprintf(w, "[%s,%s,%s,%s]", fmt.Sprintf(paidOrderJSON, 1, 100, "paid", true),
			fmt.Sprintf(paidOrderJSON, 1, 100, "paid", true), fmt.Sprintf(paidOrderJSON, 2, 101, "refunded", false), cancelled)
	})
	orders, err := c.ListPaidOrders(context.Background(), since)
	if err != nil || len(orders) != 1 {
		t.Fatalf("pedidos = %d, err = %v", len(orders), err)
	}
	o := orders[0]
	if o.ID != 1 || o.Number != 100 || o.ContactEmail != "Maria@Mail.com" || o.ContactName != "María Gómez" || !o.AcceptsMarketing {
		t.Fatalf("pedido = %+v", o)
	}
	if !o.PaidAt.Equal(time.Date(2026, 12, 16, 14, 0, 35, 0, time.UTC)) || o.Total.Cents != 5890050 {
		t.Fatalf("pago = %v total = %d", o.PaidAt, o.Total.Cents)
	}
	if len(o.Items) != 2 || o.Items[0].ImageURL != "https://cdn.tienda/boina.jpg" || o.Items[0].Variant != "Negro" ||
		o.Items[0].Price.Cents != 2945025 || o.Items[1].ImageURL != "" {
		t.Fatalf("productos = %+v", o.Items)
	}
}

func TestListPaidOrdersBadDateIsUpstream(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") != "1" {
			fmt.Fprint(w, "[]")
			return
		}
		fmt.Fprint(w, `[{"id":1,"payment_status":"paid","paid_at":"ayer","total":"1"}]`)
	})
	if _, err := c.ListPaidOrders(context.Background(), time.Now()); err == nil {
		t.Fatal("una fecha ilegible tenía que fallar")
	}
}
