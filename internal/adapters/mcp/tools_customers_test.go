package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/customerapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/customer"
)

// customerMem es una copia de clientes fija para la tool.
type customerMem struct {
	syncs  []customer.Sync
	filter customer.Filter
}

func (m *customerMem) CustomerCount(context.Context) (int, error)                  { return 0, nil }
func (m *customerMem) RedactedCustomerIDs(context.Context) (map[int64]bool, error) { return nil, nil }
func (m *customerMem) ReplaceCustomers(context.Context, []customer.Record, time.Time) error {
	return nil
}
func (m *customerMem) RecordCustomerSync(_ context.Context, s customer.Sync) error {
	m.syncs = append(m.syncs, s)
	return nil
}
func (m *customerMem) LastCustomerSync(context.Context) (customer.Sync, bool, error) {
	if len(m.syncs) == 0 {
		return customer.Sync{}, false, nil
	}
	return m.syncs[len(m.syncs)-1], true, nil
}
func (m *customerMem) LastGoodCustomerSync(context.Context) (customer.Sync, bool, error) {
	for i := len(m.syncs) - 1; i >= 0; i-- {
		if m.syncs[i].OK {
			return m.syncs[i], true, nil
		}
	}
	return customer.Sync{}, false, nil
}
func (m *customerMem) CustomerOverview(context.Context, time.Time) (customer.Overview, error) {
	return customer.Overview{Customers: 5291, WithMarketing: 5000, Buyers: 3000, RepeatBuyers: 700, NeverBought: 2291,
		ByRecency: []customer.Bucket{{Label: "compraron en los últimos 30 días", Customers: 80, WithMarketing: 75}}}, nil
}
func (m *customerMem) FindCustomers(_ context.Context, f customer.Filter, _ time.Time) (customer.Segment, error) {
	m.filter = f
	last := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	return customer.Segment{Customers: 120, WithMarketing: 110, Spent: domain.Money{Cents: 123456789},
		Examples: []customer.Example{{CustomerID: 7, FirstName: "Ana", PaidOrders: 3, Spent: domain.Money{Cents: 9000000}, LastPaidAt: &last}}}, nil
}
func (m *customerMem) RedactCustomer(context.Context, customer.Redaction, time.Time) error {
	return nil
}
func (m *customerMem) RedactStore(context.Context) error { return nil }

func TestGetCustomersTool(t *testing.T) {
	mem := &customerMem{}
	svc := customerapp.New(nil, mem, func() time.Time { return time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC) })
	h := getCustomersHandler(svc)

	env, _ := callTool(t, h, map[string]any{})
	if !env.OK || !strings.Contains(env.Warning, "Todavía no hay copia") || !strings.Contains(string(env.Data), `"last_sync":null`) {
		t.Fatalf("sin copia = %s %q", env.Data, env.Warning)
	}

	mem.syncs = []customer.Sync{{OK: true, Customers: 5291}, {Detail: "429"}}
	env, _ = callTool(t, h, map[string]any{"min_orders": 2, "not_bought_in_days": 90, "only_marketing": true, "limit": 1})
	data := string(env.Data)
	for _, want := range []string{`"customers":120`, `"first_name":"Ana"`, `"repeat_buyers":700`, `"detail":"429"`, `"customer_id":7`} {
		if !env.OK || !strings.Contains(data, want) {
			t.Fatalf("falta %q: %s %+v", want, data, env.Error)
		}
	}
	if strings.Contains(data, "@") || strings.Contains(data, "email") {
		t.Fatalf("la tool no muestra mails: %s", data)
	}
	if !strings.Contains(env.Warning, "falló") {
		t.Fatalf("aviso = %q", env.Warning)
	}
	f := mem.filter
	if *f.MinOrders != 2 || *f.NotBoughtInDays != 90 || !f.OnlyMarketing || f.Limit != 1 || f.MaxOrders != nil {
		t.Fatalf("filtro = %+v", f)
	}

	for _, bad := range []map[string]any{
		{"min_orders": 1.5}, {"min_orders": "2"}, {"limit": 99}, {"only_marketing": "sí"},
		{"bought_within_days": 0}, {"max_orders": 0, "bought_within_days": 10}, {"limit": "x"},
	} {
		if env, _ := callTool(t, h, bad); env.OK {
			t.Fatalf("%v tenía que fallar", bad)
		}
	}
}
