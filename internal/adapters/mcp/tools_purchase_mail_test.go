package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/purchasemailapp"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
)

// purchaseMem guarda plantillas y mails en memoria para las tools.
type purchaseMem struct {
	templates []purchasemail.Template
	mails     []purchasemail.Mail
}

func (m *purchaseMem) CreatePurchaseTemplate(_ context.Context, t purchasemail.Template) (purchasemail.Template, error) {
	t.ID = int64(len(m.templates) + 1)
	m.templates = append(m.templates, t)
	return t, nil
}
func (m *purchaseMem) GetPurchaseTemplate(_ context.Context, id int64) (purchasemail.Template, error) {
	return m.templates[id-1], nil
}
func (m *purchaseMem) ActivePurchaseTemplate(context.Context) (purchasemail.Template, bool, error) {
	for _, t := range m.templates {
		if t.Status == purchasemail.TemplateActive {
			return t, true, nil
		}
	}
	return purchasemail.Template{}, false, nil
}
func (m *purchaseMem) ActivatePurchaseTemplate(_ context.Context, t purchasemail.Template) error {
	m.templates[t.ID-1] = t
	return nil
}
func (m *purchaseMem) StopPurchaseTemplate(_ context.Context, t purchasemail.Template) error {
	m.templates[t.ID-1] = t
	return nil
}
func (m *purchaseMem) ClaimPurchaseMail(context.Context, purchasemail.Mail, mailquota.Gate) (purchasemail.Mail, bool, error) {
	return purchasemail.Mail{}, false, errors.New("no se usa")
}
func (m *purchaseMem) ReleasePurchaseMail(context.Context, int64) error {
	return errors.New("no se usa")
}
func (m *purchaseMem) UpdatePurchaseMail(context.Context, purchasemail.Mail, purchasemail.Status) error {
	return errors.New("no se usa")
}
func (m *purchaseMem) GetPurchaseMail(context.Context, int64) (purchasemail.Mail, error) {
	return purchasemail.Mail{}, errors.New("no se usa")
}
func (m *purchaseMem) RecentPurchaseMails(context.Context, int) ([]purchasemail.Mail, error) {
	return m.mails, nil
}

type okVerifier struct{}

func (okVerifier) Verify(context.Context, registryapp.ApprovalRequest) (string, error) {
	return "franco", nil
}

type purchaseLinksStub struct{}

func (purchaseLinksStub) PurchaseTemplate(id int64) (string, time.Time) {
	return "https://srv/aprobar-mail-compra?t=x", time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
}
func (purchaseLinksStub) PurchaseStop(id int64) (string, time.Time) {
	return "https://srv/apagar-mail-compra?t=x", time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
}

func TestPurchaseMailTools(t *testing.T) {
	mem := &purchaseMem{}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	svc := purchasemailapp.New(purchasemailapp.Deps{Store: mem, Verifier: okVerifier{}, Quota: newQuotaStub()}, purchasemailapp.Config{},
		time.UTC, func() time.Time { return now })

	env, _ := callTool(t, purchaseStopLinkHandler(svc, purchaseLinksStub{}), map[string]any{})
	if env.OK {
		t.Fatal("sin plantilla activa no hay nada que apagar")
	}
	env, _ = callTool(t, proposePurchaseMailHandler(svc, purchaseLinksStub{}), map[string]any{"subject": "¡Gracias!", "body": "Texto"})
	if !env.OK || !strings.Contains(string(env.Data), `"approval_url":"https://srv/aprobar-mail-compra`) ||
		!strings.Contains(string(env.Data), `"status":"pending"`) {
		t.Fatalf("proponer = %s %+v", env.Data, env.Error)
	}
	if env, _ := callTool(t, proposePurchaseMailHandler(svc, purchaseLinksStub{}), map[string]any{"subject": "", "body": "x"}); env.OK {
		t.Fatal("sin asunto tendría que rechazarse")
	}

	if _, err := svc.Approve(context.Background(), 1, "123456"); err != nil {
		t.Fatal(err)
	}
	mem.mails = []purchasemail.Mail{{ID: 5, OrderID: 9, OrderNumber: 1009, Status: purchasemail.StatusSent, CouponCode: "ANA10",
		Total: 1_000_000, CreatedAt: now, SentAt: &now, To: "ana@example.com"}}
	env, _ = callTool(t, getPurchaseMailHandler(svc), map[string]any{})
	data := string(env.Data)
	// sent_today y daily_cap salen del cupo de post compra (el doble no tiene nada usado).
	for _, want := range []string{`"template_id":1`, `"sent_today":0`, `"daily_cap":30`, `"coupon_code":"ANA10"`, `"order_number":1009`} {
		if !env.OK || !strings.Contains(data, want) {
			t.Errorf("estado sin %q: %s %+v", want, data, env.Error)
		}
	}
	if strings.Contains(data, "ana@example.com") {
		t.Error("el estado no tiene que mostrar direcciones de mail")
	}
	for _, bad := range []any{0.0, 51.0, 2.5} {
		if env, _ := callTool(t, getPurchaseMailHandler(svc), map[string]any{"limit": bad}); env.OK {
			t.Errorf("limit %v tendría que rechazarse", bad)
		}
	}
	env, _ = callTool(t, purchaseStopLinkHandler(svc, purchaseLinksStub{}), map[string]any{})
	if !env.OK || !strings.Contains(string(env.Data), `"stop_url":"https://srv/apagar-mail-compra`) {
		t.Fatalf("link para apagar = %s %+v", env.Data, env.Error)
	}
}
