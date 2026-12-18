package mcp

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/campaignapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// campaignMem guarda campañas en memoria; lo que no implementa no se usa acá.
type campaignMem struct {
	ports.MailCampaignStore
	campaigns []mailcampaign.Campaign
}

func (m *campaignMem) CreateMailCampaign(_ context.Context, c mailcampaign.Campaign) (mailcampaign.Campaign, error) {
	c.ID = int64(len(m.campaigns) + 1)
	m.campaigns = append(m.campaigns, c)
	return c, nil
}

func (m *campaignMem) GetMailCampaign(_ context.Context, id int64) (mailcampaign.Campaign, error) {
	if id < 1 || int(id) > len(m.campaigns) {
		return mailcampaign.Campaign{}, domain.NewError(domain.KindNotFound, "mem", mailcampaign.ErrInvalid)
	}
	return m.campaigns[id-1], nil
}

func (m *campaignMem) ListMailCampaigns(context.Context, int) ([]mailcampaign.Campaign, error) {
	return m.campaigns, nil
}

func (m *campaignMem) CampaignAudience(context.Context, mailcampaign.Segment, time.Time, time.Time) ([]mailcampaign.Recipient, error) {
	return []mailcampaign.Recipient{{CustomerID: 1, Email: "ana@example.com"}, {CustomerID: 2, Email: "eva@example.com"}}, nil
}

func (m *campaignMem) CampaignStats(context.Context, int64) ([]mailcampaign.VersionStats, error) {
	return []mailcampaign.VersionStats{{Label: "A", Recipients: 1, Sent: 1, Clicked: 1}, {Label: "B", Recipients: 1, Sent: 1}}, nil
}

func (m *campaignMem) CampaignSent(context.Context, int64) ([]mailcampaign.Recipient, error) {
	return nil, nil
}

type productStub struct{}

func (productStub) GetProduct(_ context.Context, id int64) (store.Product, error) {
	stock := 3
	return store.Product{ID: id, Name: "Piluso", Published: true, Variants: []store.Variant{{Price: domain.Money{Cents: 4_500_000}, Stock: &stock}}}, nil
}

type campaignLinksStub struct{}

func (campaignLinksStub) CampaignApprove(int64) (string, time.Time) {
	return "https://srv/aprobar-campana?t=x", time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
}
func (campaignLinksStub) CampaignStop(int64) (string, time.Time) {
	return "https://srv/frenar-campana?t=x", time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
}

func campaignArgs() map[string]any {
	version := func(subject string) map[string]any {
		return map[string]any{"subject": subject, "body": "Llegó lo nuevo.", "send_hour": 10.0, "product_ids": []any{7.0}}
	}
	return map[string]any{
		"name": "Semana 1", "variable": "asunto", "versions": []any{version("Verano"), version("{nombre}, tu sombrero")},
		"bought_within_days": 365.0, "start_date": "2026-12-21", "skip_dates": []any{"2026-12-25"}, "daily_limit": 70.0,
	}
}

func TestMailCampaignTools(t *testing.T) {
	art := time.FixedZone("ART", -3*3600)
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, art)
	mem := &campaignMem{}
	svc := campaignapp.New(campaignapp.Deps{Store: mem, Products: productStub{}, Quota: newQuotaStub()}, campaignapp.Config{}, art,
		func() time.Time { return now })

	env, _ := callTool(t, proposeMailCampaignHandler(svc, campaignLinksStub{}), campaignArgs())
	data := string(env.Data)
	for _, want := range []string{`"campaign_id":1`, `"audience_today":2`, `"per_version":1`, `"approval_url":"https://srv/aprobar-campana`,
		`"start_date":"2026-12-21"`, `"skip_dates":["2026-12-25"]`, `"label":"B"`, `"price":"45.000 pesos"`, `"variable":"asunto"`} {
		if !env.OK || !strings.Contains(data, want) {
			t.Errorf("proponer sin %q: %s %+v", want, data, env.Error)
		}
	}
	if strings.Contains(data, "ana@example.com") {
		t.Error("la propuesta no tiene que mostrar direcciones de mail")
	}

	for name, mutate := range map[string]func(a map[string]any){
		"fecha mala":       func(a map[string]any) { a["start_date"] = "21/12" },
		"versión sin hora": func(a map[string]any) { a["versions"] = []any{map[string]any{"subject": "x", "body": "y"}} },
		"tres versiones":   func(a map[string]any) { a["versions"] = []any{1.0, 2.0, 3.0} },
		"dos cambios": func(a map[string]any) {
			a["versions"].([]any)[1].(map[string]any)["send_hour"] = 20.0
		},
		"producto malo": func(a map[string]any) { a["versions"].([]any)[0].(map[string]any)["product_ids"] = []any{-1.0} },
		"skip malo":     func(a map[string]any) { a["skip_dates"] = []any{"mañana"} },
		"grupo malo":    func(a map[string]any) { a["min_orders"] = "uno" },
	} {
		a := campaignArgs()
		mutate(a)
		if env, _ := callTool(t, proposeMailCampaignHandler(svc, campaignLinksStub{}), a); env.OK {
			t.Errorf("%s: tendría que rechazarse", name)
		}
	}

	env, _ = callTool(t, getMailCampaignsHandler(svc), map[string]any{})
	if !env.OK || !strings.Contains(string(env.Data), `"daily_cap":90`) || !strings.Contains(string(env.Data), `"status":"pending"`) {
		t.Fatalf("lista = %s %+v", env.Data, env.Error)
	}
	env, _ = callTool(t, getMailCampaignsHandler(svc), map[string]any{"campaign_id": 1.0})
	if !env.OK || !strings.Contains(string(env.Data), `"results":[{`) || !strings.Contains(string(env.Data), `"clicked":1`) {
		t.Fatalf("detalle = %s %+v", env.Data, env.Error)
	}
	if env, _ := callTool(t, getMailCampaignsHandler(svc), map[string]any{"campaign_id": 9.0}); env.OK {
		t.Fatal("una campaña que no existe tiene que dar error")
	}

	if env, _ := callTool(t, campaignStopLinkHandler(svc, campaignLinksStub{}), map[string]any{"campaign_id": 1.0}); env.OK {
		t.Fatal("una campaña pendiente no se frena")
	}
	mem.campaigns[0].Status = mailcampaign.StatusSending
	env, _ = callTool(t, campaignStopLinkHandler(svc, campaignLinksStub{}), map[string]any{"campaign_id": 1.0})
	if !env.OK || !strings.Contains(string(env.Data), `"stop_url":"https://srv/frenar-campana`) {
		t.Fatalf("link para frenar = %s %+v", env.Data, env.Error)
	}
}

// testMailMem suma a campaignMem las pruebas de una campaña.
type testMailMem struct {
	campaignMem
	tests []mailcampaign.TestMail
}

func (m *testMailMem) ReserveCampaignTest(_ context.Context, t mailcampaign.TestMail, _ mailquota.Gate) (mailcampaign.TestMail, bool, error) {
	t.ID = int64(len(m.tests) + 1)
	m.tests = append(m.tests, t)
	return t, true, nil
}

func (m *testMailMem) FinishCampaignTest(_ context.Context, t mailcampaign.TestMail) error {
	m.tests[t.ID-1] = t
	return nil
}

func (m *testMailMem) LatestCampaignTest(_ context.Context, id int64) (mailcampaign.TestMail, bool, error) {
	for i := len(m.tests) - 1; i >= 0; i-- {
		if m.tests[i].CampaignID == id && m.tests[i].Status == mailcampaign.TestSent {
			return m.tests[i], true, nil
		}
	}
	return mailcampaign.TestMail{}, false, nil
}

type mailerStub struct{ sent []ports.OutgoingMail }

func (m *mailerStub) Send(_ context.Context, out ports.OutgoingMail) (string, error) {
	m.sent = append(m.sent, out)
	return "re_1", nil
}

func TestSendTestMailTool(t *testing.T) {
	art := time.FixedZone("ART", -3*3600)
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, art)
	mem, mailer := &testMailMem{}, &mailerStub{}
	svc := campaignapp.New(campaignapp.Deps{Store: mem, Products: productStub{}, Mailer: mailer, Quota: newQuotaStub()},
		campaignapp.Config{TestRecipients: []string{"franco@example.com"}}, art, func() time.Time { return now })

	if env, _ := callTool(t, proposeMailCampaignHandler(svc, campaignLinksStub{}), campaignArgs()); !env.OK ||
		!strings.Contains(string(env.Data), "send_test_mail") {
		t.Fatalf("la propuesta tiene que pedir la prueba: %s", env.Data)
	}
	env, _ := callTool(t, sendTestMailHandler(svc, campaignLinksStub{}), map[string]any{"campaign_id": 1.0})
	data := string(env.Data)
	for _, want := range []string{`"campaign_id":1`, `"versions":["A","B"]`, `"mails_sent":2`, `"recipients":1`,
		`"approval_url":"https://srv/aprobar-campana`} {
		if !env.OK || !strings.Contains(data, want) {
			t.Errorf("prueba sin %q: %s %+v", want, data, env.Error)
		}
	}
	if strings.Contains(data, "franco@example.com") {
		t.Error("los mails de prueba no pasan por Duet")
	}
	if len(mailer.sent) != 2 || mailer.sent[0].To != "franco@example.com" {
		t.Fatalf("mails %+v", mailer.sent)
	}
	if env, _ := callTool(t, sendTestMailHandler(svc, campaignLinksStub{}), map[string]any{"campaign_id": 9.0}); env.OK {
		t.Fatal("una campaña que no existe tiene que dar error")
	}
	if env, _ := callTool(t, sendTestMailHandler(svc, campaignLinksStub{}), map[string]any{}); env.OK {
		t.Fatal("sin campaign_id tiene que dar error")
	}
}

// imageStub es el bucket con una sola imagen.
type imageStub struct{}

func (imageStub) Stat(_ context.Context, key string) (creative.Object, error) {
	if key != "uploads/verano.jpg" {
		return creative.Object{}, domain.NewError(domain.KindNotFound, "stub", creative.ErrNotFound)
	}
	return creative.Object{Key: key, Size: 900 << 10, ContentType: "image/jpeg"}, nil
}

func (imageStub) Get(context.Context, string) (io.ReadCloser, creative.Object, error) {
	return nil, creative.Object{}, domain.NewError(domain.KindNotFound, "stub", creative.ErrNotFound)
}

func TestProposeMailCampaignWithAClickableImage(t *testing.T) {
	art := time.FixedZone("ART", -3*3600)
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, art)
	svc := campaignapp.New(campaignapp.Deps{Store: &campaignMem{}, Products: productStub{}, Images: imageStub{}, Quota: newQuotaStub()},
		campaignapp.Config{}, art, func() time.Time { return now })
	args := map[string]any{
		"name": "Semana 1", "start_date": "2026-12-21", "daily_limit": 70.0, "button_text": "Quiero el mío",
		"versions": []any{map[string]any{"subject": "Verano", "send_hour": 10.0,
			"image_key": "uploads/verano.jpg", "image_alt": "Capelinas de verano"}},
	}
	env, _ := callTool(t, proposeMailCampaignHandler(svc, campaignLinksStub{}), args)
	data := string(env.Data)
	if !env.OK || !strings.Contains(data, `"image_key":"uploads/verano.jpg"`) || !strings.Contains(data, `"image_alt":"Capelinas de verano"`) {
		t.Fatalf("propuesta con imagen: %s %+v", data, env.Error)
	}

	args["versions"].([]any)[0].(map[string]any)["image_key"] = "uploads/no-esta.jpg"
	if env, _ := callTool(t, proposeMailCampaignHandler(svc, campaignLinksStub{}), args); env.OK {
		t.Fatal("una imagen que no está en el bucket tiene que rechazarse")
	}
}
