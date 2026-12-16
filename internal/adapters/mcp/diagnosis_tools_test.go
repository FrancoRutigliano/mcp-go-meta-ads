package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

func diagnosisData(t *testing.T, fake *fakeReader) diagnosisDTO {
	t.Helper()
	h := diagnosisHandler(app.NewGetAccountDiagnosis(fake))
	res, err := h(context.Background(), newRequest(nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var d diagnosisDTO
	dataOf(t, res, &d)
	return d
}

func TestDiagnosisHandler_EverythingPaused(t *testing.T) {
	limit := domain.Money{Cents: 50_000_000}
	fake := &fakeReader{
		account: domain.AccountInfo{Name: "Mas Hats", Status: domain.AccountActive,
			SpendCap: &limit, AmountSpent: domain.Money{Cents: 31_314_101}},
		campaigns: []domain.Campaign{{ID: "c1", Status: domain.CampaignPaused}, {ID: "c2", Status: domain.CampaignPaused}},
		adIssues:  []domain.AdIssue{{AdID: "ad9", AdName: "Gorra", Summary: "Revisión rechazada", Message: "Tu anuncio se rechazó."}},
		acts: []domain.Activity{{
			Type: "update_campaign_run_status", Description: "Se ha actualizado el estado de la campaña",
			ObjectName: "Ventas Fríos", Actor: "SOMBREROS", OldValue: "Activa", NewValue: "Inactiva",
			Time: time.Date(2026, 12, 8, 13, 10, 0, 0, time.UTC),
		}},
	}

	d := diagnosisData(t, fake)

	if d.Account.Name != "Mas Hats" || d.Account.Status != 1 || d.Account.StatusText != "activa" {
		t.Errorf("cuenta inesperada: %+v", d.Account)
	}
	if d.Account.SpendCap == nil || *d.Account.SpendCap != 500000 || d.Account.AmountSpent != 313141.01 {
		t.Errorf("límite de gasto inesperado: %+v", d.Account)
	}
	if d.ActiveCampaigns == nil || *d.ActiveCampaigns != 0 || d.TotalCampaigns == nil || *d.TotalCampaigns != 2 {
		t.Errorf("campañas: %v de %v", d.ActiveCampaigns, d.TotalCampaigns)
	}
	if len(d.Findings) != 2 {
		t.Fatalf("se esperaban dos hallazgos: %+v", d.Findings)
	}
	first, second := d.Findings[0], d.Findings[1]
	if first.Code != "no_active_campaigns" || first.Severity != "blocker" || !strings.Contains(first.Message, "Ventas Fríos") {
		t.Errorf("el bloqueo va primero: %+v", first)
	}
	if second.Code != "ad_issue" || second.Severity != "warning" || second.AdID != "ad9" ||
		!strings.Contains(second.Message, "Revisión rechazada. Tu anuncio se rechazó.") {
		t.Errorf("anuncio con problemas inesperado: %+v", second)
	}
	if len(d.RecentChanges) != 1 || d.RecentChanges[0].ObjectName != "Ventas Fríos" || d.RecentChanges[0].NewValue != "Inactiva" ||
		d.RecentChanges[0].Time == nil || !d.RecentChanges[0].Time.Equal(time.Date(2026, 12, 8, 13, 10, 0, 0, time.UTC)) {
		t.Errorf("últimos cambios inesperados: %+v", d.RecentChanges)
	}
}

func TestDiagnosisHandler_HealthyAccount(t *testing.T) {
	fake := &fakeReader{
		account:   domain.AccountInfo{Name: "Mas Hats", Status: domain.AccountActive},
		campaigns: []domain.Campaign{{ID: "c1", Status: domain.CampaignActive}},
	}

	d := diagnosisData(t, fake)

	if len(d.Findings) != 0 || d.Findings == nil {
		t.Errorf("sin trabas debe venir una lista vacía: %+v", d.Findings)
	}
	if d.Account.SpendCap != nil {
		t.Errorf("sin límite de gasto debe venir null: %v", *d.Account.SpendCap)
	}
}

func TestDiagnosis_ManyAdIssuesAreCapped(t *testing.T) {
	var issues []domain.AdIssue
	for i := 0; i < maxIssuesShown+3; i++ {
		issues = append(issues, domain.AdIssue{AdName: "a"})
	}
	fake := &fakeReader{account: domain.AccountInfo{Status: domain.AccountActive}, adIssues: issues}

	d := diagnosisData(t, fake)

	n := 0
	for _, f := range d.Findings {
		if f.Code == "ad_issue" {
			n++
		}
	}
	if n != maxIssuesShown || d.AdIssuesOmitted != 3 {
		t.Errorf("tope de anuncios mal aplicado: %d listados, %d afuera", n, d.AdIssuesOmitted)
	}
}

func TestDiagnosis_ListsWhatCouldNotBeChecked(t *testing.T) {
	d := toDiagnosisDTO(app.AccountDiagnosis{
		Account:         domain.AccountInfo{Status: domain.AccountActive},
		ActiveCampaigns: -1, TotalCampaigns: -1,
		Unavailable: []string{"campañas", "historial de cambios"},
	})

	if d.ActiveCampaigns != nil || d.TotalCampaigns != nil || len(d.Unavailable) != 2 || d.Unavailable[1] != "historial de cambios" {
		t.Errorf("faltantes mal informados: %+v", d)
	}
}

// Meta suele repetir el resumen al principio del mensaje: no se muestra dos veces.
func TestAdIssueText_DoesNotRepeatSummary(t *testing.T) {
	got := adIssueText(domain.AdIssue{
		AdName:  "Carrousel verano",
		Summary: "Los recortes superan las dimensiones",
		Message: "Los recortes superan las dimensiones: No pueden superar lo permitido.",
	})

	want := "Anuncio «Carrousel verano» con problemas: Los recortes superan las dimensiones: No pueden superar lo permitido."
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestFindingText_SingularAndCaps(t *testing.T) {
	one := findingText(app.Finding{Kind: app.FindingLearningLimited, AdSets: []string{"Frío"}})
	if !strings.Contains(one, "en 1 conjunto activo: Frío") {
		t.Errorf("singular: %q", one)
	}

	var many []string
	for i := 0; i < maxNamesShown+2; i++ {
		many = append(many, "x")
	}
	got := findingText(app.Finding{Kind: app.FindingLearningLimited, AdSets: many})
	if !strings.Contains(got, "y 2 más") {
		t.Errorf("tope de nombres: %q", got)
	}
}

func TestFindingText_PaymentWarning(t *testing.T) {
	acc := domain.AccountInfo{Status: domain.AccountInGracePeriod}
	got := findingText(app.Finding{Kind: app.FindingAccountPayment, Account: &acc})
	if !strings.Contains(got, "período de gracia") || !strings.Contains(got, "todavía publica") {
		t.Errorf("got %q", got)
	}
}

// 02:00 UTC del 9/12 es 23:00 del 8/12 en Argentina; el texto incluye quién lo hizo.
func TestNoActiveText_ArgentinaTimeAndActor(t *testing.T) {
	got := noActiveText(&domain.Activity{ObjectName: "Ventas", Actor: "SOMBREROS", Time: time.Date(2026, 12, 9, 2, 0, 0, 0, time.UTC)})
	if !strings.Contains(got, "08/12/2026 a las 23:00") || !strings.Contains(got, "por SOMBREROS") {
		t.Errorf("got %q", got)
	}
}

func TestDiagnosis_TruncatedTotalAndLookback(t *testing.T) {
	d := toDiagnosisDTO(app.AccountDiagnosis{
		Account:         domain.AccountInfo{Status: domain.AccountActive},
		ActiveCampaigns: 0, TotalCampaigns: 500, TotalTruncated: true,
		RecentChanges: []domain.Activity{{Description: "x"}},
	})
	if d.TotalCampaigns == nil || *d.TotalCampaigns != 500 || !d.TotalTruncated || *d.ActiveCampaigns != 0 {
		t.Errorf("total truncado: %+v", d)
	}
	if d.RecentChangesDays != 14 || d.RecentChanges[0].Time != nil {
		t.Errorf("período del historial o fecha ilegible: %+v", d)
	}
}

func TestDisableReasonES(t *testing.T) {
	if got := disableReasonES(3); got != " por problema con el pago" {
		t.Errorf("got %q", got)
	}
	if got := disableReasonES(42); got != " (motivo 42 de Meta)" {
		t.Errorf("got %q", got)
	}
}
