package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/mailquotaapp"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
)

// quotaStub es un cupo fijo, sin nada usado, para los tests de las tools.
type quotaStub struct{ settings mailquota.Settings }

func newQuotaStub() quotaStub {
	return quotaStub{settings: mailquota.Defaults(mailquota.InitialCaps{Recovery: 100, Purchase: 30, Campaign: 90})}
}

func (q quotaStub) Kind(_ context.Context, k mailquota.Kind) (mailquota.KindReport, error) {
	for _, r := range q.settings.Report(mailquota.Usage{}).Kinds {
		if r.Kind == k {
			return r, nil
		}
	}
	return mailquota.KindReport{}, errors.New("tipo desconocido")
}

func (q quotaStub) Gate(k mailquota.Kind, mails int) mailquota.Gate {
	return mailquota.Gate{Kind: k, Mails: mails}
}

func (q quotaStub) Status(context.Context) (mailquotaapp.Status, error) {
	u := mailquota.Usage{Day: map[mailquota.Kind]int{mailquota.KindCampaign: 12}, Month: 340}
	return mailquotaapp.Status{Settings: q.settings, Report: q.settings.Report(u)}, nil
}

type quotaLinksStub struct{}

func (quotaLinksStub) MailQuota() (string, time.Time) {
	return "https://srv/cupos?t=x", time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
}

type failingQuota struct{}

func (failingQuota) Status(context.Context) (mailquotaapp.Status, error) {
	return mailquotaapp.Status{}, errors.New("la base no responde")
}

func TestGetMailQuotaTool(t *testing.T) {
	env, _ := callTool(t, getMailQuotaHandler(newQuotaStub(), quotaLinksStub{}), map[string]any{})
	if !env.OK {
		t.Fatalf("falló: %+v", env)
	}
	data := string(env.Data)
	for _, want := range []string{`"change_link":"https://srv/cupos?t=x"`, `"kind":"campana","used_today":12,"reserved":0,"cap":90,"free_now":78`,
		`"kind":"carrito","used_today":0,"reserved":100,"cap":100,"free_now":100`, `"month_used":340`, `"month_free":-1`} {
		if !strings.Contains(data, want) {
			t.Errorf("falta %s en %s", want, data)
		}
	}
	if ro := getMailQuotaTool().Annotations.ReadOnlyHint; ro == nil || !*ro {
		t.Error("get_mail_quota es de solo lectura")
	}
}

func TestGetMailQuotaToolError(t *testing.T) {
	env, _ := callTool(t, getMailQuotaHandler(failingQuota{}, quotaLinksStub{}), map[string]any{})
	if env.OK {
		t.Fatal("sin la base no puede dar ok")
	}
}

func TestGetMailQuotaIsAStoreTool(t *testing.T) {
	if ProfileAds.Includes(getMailQuotaName) || !ProfileStore.Includes(getMailQuotaName) {
		t.Fatal("get_mail_quota va en /mcp/tienda, no en anuncios")
	}
}
