package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/recoveryapp"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

var recNow = time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)

const recCartURL = "https://www.mashats.com.ar/checkout/v3/proxy/7/tok"

type recCarts struct{ c recovery.Checkout }

func (f recCarts) ListAbandonedCheckouts(context.Context, time.Time) ([]recovery.Checkout, error) {
	return []recovery.Checkout{f.c}, nil
}
func (f recCarts) GetCheckout(context.Context, int64) (recovery.Checkout, error) { return f.c, nil }
func (recCarts) AssignCoupon(context.Context, int64, int64) error                { return nil }

type recStore struct{ saved []recovery.Email }

func (s *recStore) CreateRecoveryEmail(_ context.Context, e recovery.Email) (recovery.Email, error) {
	if len(s.saved) > 0 {
		return recovery.Email{}, recovery.ErrAlreadyProposed
	}
	e.ID = 31
	s.saved = append(s.saved, e)
	return e, nil
}
func (s *recStore) GetRecoveryEmail(context.Context, int64) (recovery.Email, error) {
	return recovery.Email{}, errors.New("no usado")
}
func (s *recStore) BlockingRecoveryEmail(context.Context, int64) (recovery.Email, bool, error) {
	return recovery.Email{}, false, nil
}
func (s *recStore) UpdateRecoveryEmail(context.Context, recovery.Email, recovery.Status) error {
	return nil
}
func (s *recStore) ClaimRecoveryEmail(context.Context, recovery.Email, mailquota.Gate) error {
	return nil
}
func (s *recStore) PendingRecoveryEmails(context.Context, time.Time, int) ([]recovery.Email, error) {
	out := make([]recovery.Email, 0, len(s.saved))
	for _, e := range s.saved {
		e.Status = recovery.StatusPending
		out = append(out, e)
	}
	return out, nil
}
func (s *recStore) IsUnsubscribed(context.Context, string) (bool, error) { return false, nil }
func (s *recStore) Unsubscribe(context.Context, string, time.Time) error { return nil }

type noMailer struct{}

func (noMailer) Send(context.Context, ports.OutgoingMail) (string, error) {
	return "", errors.New("proponer no manda")
}

type recLinks struct{}

func (recLinks) RecoveryEmail(id int64) (string, time.Time) {
	return fmt.Sprintf("https://mcp.example/aprobar-mail?t=%d", id), recNow.Add(48 * time.Hour)
}
func (recLinks) RecoveryBatch(cutoff time.Time) (string, time.Time) {
	return fmt.Sprintf("https://mcp.example/aprobar-lote?t=%d", cutoff.Unix()), recNow.Add(48 * time.Hour)
}
func (recLinks) Unsubscribe(int64) string { return "https://mcp.example/baja?t=x" }

func recoveryService() (*recoveryapp.Service, *recStore) {
	cart := recovery.Checkout{ID: 7, ContactName: "Ana", ContactEmail: "ana@example.com", Total: domain.Money{Cents: 123450},
		RecoveryURL: recCartURL, CreatedAt: recNow.Add(-time.Hour),
		Items: []recovery.Item{{ProductID: 1, Name: "Boina", Quantity: 1, Price: domain.Money{Cents: 123450}}}}
	st := &recStore{}
	svc := recoveryapp.New(recoveryapp.Deps{Checkouts: recCarts{cart}, Store: st, Mailer: noMailer{},
		Verifier: registryapp.DenyAll{}, Links: recLinks{}, Quota: newQuotaStub()}, recoveryapp.Config{}, time.UTC,
		func() time.Time { return recNow })
	return svc, st
}

func TestAbandonedCheckoutsTool_SummaryAndCartsInPesos(t *testing.T) {
	svc, _ := recoveryService()
	env, _ := callTool(t, abandonedCheckoutsHandler(svc), map[string]any{"days": 3.0})
	data := string(env.Data)
	for _, want := range []string{`"days":3`, `"total":"1.234,50 pesos"`, `"average":"1.234,50 pesos"`, `"abandoned_checkout_url":"` + recCartURL,
		`"contact_email":"ana@example.com"`, `"name":"Boina"`, `"carts":1`} {
		if !strings.Contains(data, want) {
			t.Errorf("falta %s en %s", want, data)
		}
	}
	if env, _ := callTool(t, abandonedCheckoutsHandler(svc), map[string]any{"days": 31.0}); env.OK {
		t.Fatal("más de 30 días se rechaza")
	}
}

func TestProposeRecoveryEmailTool_ReturnsApprovalLinkAndSendsNothing(t *testing.T) {
	svc, st := recoveryService()
	args := map[string]any{"checkout_id": 7.0, "subject": "Tu boina te espera", "body": "Hola Ana, volvé: " + recCartURL}

	env, _ := callTool(t, proposeRecoveryEmailHandler(svc, recLinks{}), args)

	if !env.OK || !strings.Contains(string(env.Data), `"approval_url":"https://mcp.example/aprobar-mail?t=31"`) ||
		!strings.Contains(string(env.Data), `"status":"pending"`) || len(st.saved) != 1 {
		t.Fatalf("respuesta = %s / %+v", env.Data, env.Error)
	}
	if again, _ := callTool(t, proposeRecoveryEmailHandler(svc, recLinks{}), args); again.OK || !strings.Contains(again.Error.Message, "uno solo por carrito") {
		t.Fatalf("segundo mail: %+v", again.Error)
	}
	noLink := map[string]any{"checkout_id": 7.0, "subject": "x", "body": "Hola Ana"}
	if env, _ := callTool(t, proposeRecoveryEmailHandler(svc, recLinks{}), noLink); env.OK {
		t.Fatal("sin el link al carrito se rechaza")
	}
}

func TestProposeRecoveryEmailTool_CouponOnlyOnBigCarts(t *testing.T) {
	svc, st := recoveryService() // 1.234,50 pesos
	args := map[string]any{"checkout_id": 7.0, "subject": "Tu boina", "body": "Hola", "coupon_percent": 10.0}

	env, _ := callTool(t, proposeRecoveryEmailHandler(svc, recLinks{}), args)

	if env.OK || !strings.Contains(env.Error.Message, "100.000 pesos") || len(st.saved) != 0 {
		t.Fatalf("respuesta = %s / %+v", env.Data, env.Error)
	}
}

func TestRecoveryBatchLinkTool_ListsThePendingEmailsAndTheLink(t *testing.T) {
	svc, _ := recoveryService()
	if env, _ := callTool(t, recoveryBatchLinkHandler(svc, recLinks{}), map[string]any{}); env.OK {
		t.Fatalf("sin mails pendientes tiene que fallar: %s", env.Data)
	}
	if _, err := svc.Propose(context.Background(), recovery.Draft{CheckoutID: 7, Subject: "Tu boina", Body: "Hola"}); err != nil {
		t.Fatal(err)
	}

	env, _ := callTool(t, recoveryBatchLinkHandler(svc, recLinks{}), map[string]any{})

	data := string(env.Data)
	for _, want := range []string{`"count":1`, `"email_id":31`, `"approval_url":"https://mcp.example/aprobar-lote?t=`, `"to":"ana@example.com"`} {
		if !strings.Contains(data, want) {
			t.Errorf("falta %s en %s", want, data)
		}
	}
}

func TestPesosText(t *testing.T) {
	cases := map[int64]string{0: "0 pesos", 2990000: "29.900 pesos", 123450: "1.234,50 pesos", 100000005: "1.000.000,05 pesos"}
	for cents, want := range cases {
		if got := pesosText(domain.Money{Cents: cents}); got != want {
			t.Errorf("%d: %q", cents, got)
		}
	}
}
