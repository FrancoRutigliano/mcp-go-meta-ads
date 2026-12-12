package meta

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func TestGetAccountInfo(t *testing.T) {
	var gotFields string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotFields = r.URL.Query().Get("fields")
		w.Write([]byte(`{"id":"act_331498724","name":"Mas Hats","account_status":1,"disable_reason":0,
			"spend_cap":"50000000","amount_spent":"31314101","currency":"ARS"}`))
	})

	info, err := client.GetAccountInfo(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, f := range []string{"account_status", "disable_reason", "spend_cap", "amount_spent"} {
		if !strings.Contains(gotFields, f) {
			t.Errorf("fields no pide %q", f)
		}
	}
	if info.Name != "Mas Hats" || info.Status != domain.AccountActive || info.DisableReason != 0 {
		t.Errorf("info mal leída: %+v", info)
	}
	if info.SpendCap == nil || info.SpendCap.Cents != 50_000_000 || info.AmountSpent.Cents != 31_314_101 {
		t.Errorf("montos mal leídos: cap=%v gastado=%v", info.SpendCap, info.AmountSpent)
	}
}

// spend_cap "0" o ausente significa que la cuenta no tiene límite de gasto.
func TestGetAccountInfo_NoSpendCap(t *testing.T) {
	for _, body := range []string{`{"account_status":1,"spend_cap":"0","amount_spent":"10"}`, `{"account_status":1,"amount_spent":"10"}`} {
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) })

		info, err := client.GetAccountInfo(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if info.SpendCap != nil {
			t.Errorf("%s: SpendCap = %v, want nil", body, info.SpendCap)
		}
	}
}

func TestListAdIssues(t *testing.T) {
	var gotStatus string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotStatus = r.URL.Query().Get("effective_status")
		w.Write([]byte(`{"data":[
			{"id":"a1","name":"Gorra","campaign_id":"c1","effective_status":"WITH_ISSUES",
			 "issues_info":[{"error_summary":"Revisión rechazada","error_message":"Tu anuncio se rechazó."}]},
			{"id":"a2","name":"Sombrero","campaign_id":"c2","effective_status":"DISAPPROVED"}
		]}`))
	})

	issues, err := client.ListAdIssues(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(gotStatus, "WITH_ISSUES") || !strings.Contains(gotStatus, "DISAPPROVED") {
		t.Errorf("effective_status = %q", gotStatus)
	}
	if len(issues) != 2 {
		t.Fatalf("esperaba 2, vinieron %d", len(issues))
	}
	if issues[0].Summary != "Revisión rechazada" || issues[0].Message != "Tu anuncio se rechazó." || issues[0].AdName != "Gorra" {
		t.Errorf("issue mal leído: %+v", issues[0])
	}
	if issues[1].Status != "DISAPPROVED" || issues[1].Summary != "" {
		t.Errorf("issue sin detalle mal leído: %+v", issues[1])
	}
}

func TestListActivities(t *testing.T) {
	var gotSince string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotSince = r.URL.Query().Get("since")
		w.Write([]byte(`{"data":[
			{"event_type":"update_campaign_run_status","translated_event_type":"Se ha actualizado el estado de la campaña",
			 "event_time":"2026-12-08T13:10:02+0000","object_id":"c1","object_name":"Ventas","object_type":"CAMPAIGN_GROUP",
			 "actor_name":"SOMBREROS","extra_data":"{\"old_value\":\"Activa\",\"new_value\":\"Inactiva\",\"type\":\"run_status\"}"},
			{"event_type":"ad_account_billing_charge","translated_event_type":"Cuenta facturada",
			 "event_time":"2026-12-08T13:08:42+0000","object_name":"Mas Hats","actor_name":"Meta",
			 "extra_data":"{\"currency\":\"ARS\",\"new_value\":650000}"},
			{"event_type":"x","event_time":"ilegible","extra_data":"no es json"}
		]}`))
	})
	since := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)

	acts, err := client.ListActivities(context.Background(), since)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotSince != "1795824000" {
		t.Errorf("since = %q, want unix de 28/11", gotSince)
	}
	if len(acts) != 3 {
		t.Fatalf("esperaba 3, vinieron %d", len(acts))
	}
	a := acts[0]
	if a.Description != "Se ha actualizado el estado de la campaña" || a.ObjectName != "Ventas" || a.Actor != "SOMBREROS" ||
		a.OldValue != "Activa" || a.NewValue != "Inactiva" || !a.Time.Equal(time.Date(2026, 12, 8, 13, 10, 2, 0, time.UTC)) {
		t.Errorf("actividad mal leída: %+v", a)
	}
	if acts[1].NewValue != "650000" {
		t.Errorf("valor numérico mal leído: %q", acts[1].NewValue)
	}
	if !acts[2].Time.IsZero() || acts[2].OldValue != "" {
		t.Errorf("una actividad ilegible debe quedar sin fecha ni valores: %+v", acts[2])
	}
}
