package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/mailresults"
	"github.com/mashats/meta-ads-manager/internal/domain/mailevent"
)

type resultsStore struct{ rs []mailevent.Result }

func (r resultsStore) SaveMailEvent(context.Context, mailevent.Event) (bool, error) { return true, nil }
func (r resultsStore) RecipientOf(context.Context, string) (string, bool, error) {
	return "", false, nil
}
func (r resultsStore) MailResults(context.Context, time.Time, mailevent.MailKind, int) ([]mailevent.Result, error) {
	return r.rs, nil
}
func (r resultsStore) Unsubscribe(context.Context, string, time.Time) error { return nil }

func TestEmailResultsTool_ListAndTotals(t *testing.T) {
	at := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	st := resultsStore{rs: []mailevent.Result{
		{Kind: mailevent.KindCart, MailID: 2, CheckoutID: 20, Subject: "Tu carrito", CouponCode: "ANA10", SentAt: at, DeliveredAt: at, FirstOpenAt: at, Opens: 3, Clicks: 1, FirstClickAt: at},
		{Kind: mailevent.KindCart, MailID: 1, CheckoutID: 10, Subject: "Te quedó algo", SentAt: at, DeliveredAt: at},
		{Kind: mailevent.KindCart, MailID: 3, CheckoutID: 30, Subject: "Hola", SentAt: at, BouncedAt: at, BounceType: "Permanent"},
	}}
	svc := mailresults.New(st, st, func() time.Time { return at })

	env, _ := callTool(t, emailResultsHandler(svc), map[string]any{"days": 7.0})

	if !env.OK {
		t.Fatalf("error = %+v", env.Error)
	}
	data := string(env.Data)
	for _, want := range []string{`"sent":3`, `"delivered":2`, `"opened":1`, `"clicked":1`, `"bounced":1`,
		`"open_rate_pct":33.3`, `"coupon_code":"ANA10"`, `"first_open_at":""`, `"bounce_type":"Permanent"`} {
		if !strings.Contains(data, want) {
			t.Errorf("falta %s en %s", want, data)
		}
	}
}

func TestEmailResultsTool_RejectsBadDays(t *testing.T) {
	st := resultsStore{}
	svc := mailresults.New(st, st, time.Now)
	for _, d := range []float64{-1, 2.5, 181} {
		if env, _ := callTool(t, emailResultsHandler(svc), map[string]any{"days": d}); env.OK {
			t.Errorf("days %v tendría que rechazarse", d)
		}
	}
}
