package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

func diagnosisText(t *testing.T, fake *fakeReader) string {
	t.Helper()
	h := diagnosisHandler(app.NewGetAccountDiagnosis(fake))
	res, err := h(context.Background(), newRequest(nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return resultText(res)
}

func TestDiagnosisHandler_EverythingPaused(t *testing.T) {
	limit := domain.Money{Cents: 50_000_000}
	fake := &fakeReader{
		account: domain.AccountInfo{Name: "Mas Hats", Status: domain.AccountActive,
			SpendCap: &limit, AmountSpent: domain.Money{Cents: 31_314_101}},
		campaigns: []domain.Campaign{{ID: "c1", Status: domain.CampaignPaused}, {ID: "c2", Status: domain.CampaignPaused}},
		adIssues:  []domain.AdIssue{{AdName: "Gorra", Summary: "Revisión rechazada", Message: "Tu anuncio se rechazó."}},
		acts: []domain.Activity{{
			Type: "update_campaign_run_status", Description: "Se ha actualizado el estado de la campaña",
			ObjectName: "Ventas Fríos", Actor: "SOMBREROS", OldValue: "Activa", NewValue: "Inactiva",
			Time: time.Date(2026, 12, 8, 13, 10, 0, 0, time.UTC),
		}},
	}

	out := diagnosisText(t, fake)

	for _, want := range []string{
		"Diagnóstico de la cuenta Mas Hats",
		"Campañas publicando: 0 de 2",
		"🔴 Bloqueos",
		"No hay ninguna campaña activa",
		"08/12/2026 a las 10:10",
		"Ventas Fríos",
		"⚠️ Para revisar",
		"Anuncio «Gorra» con problemas: Revisión rechazada. Tu anuncio se rechazó.",
		"Límite de gasto: usaste $313.141 de $500.000 (63%)",
		"Últimos cambios",
		"08/12 10:10 — SOMBREROS: Se ha actualizado el estado de la campaña «Ventas Fríos» (Activa → Inactiva)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en:\n%s", want, out)
		}
	}
	if strings.Index(out, "🔴 Bloqueos") > strings.Index(out, "⚠️ Para revisar") {
		t.Errorf("los bloqueos van primero:\n%s", out)
	}
}

func TestDiagnosisHandler_HealthyAccount(t *testing.T) {
	fake := &fakeReader{
		account:   domain.AccountInfo{Name: "Mas Hats", Status: domain.AccountActive},
		campaigns: []domain.Campaign{{ID: "c1", Status: domain.CampaignActive}},
	}

	out := diagnosisText(t, fake)

	for _, want := range []string{"✅ No encontré trabas de configuración", "Sin límite de gasto"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en:\n%s", want, out)
		}
	}
}

func TestDiagnosisHandler_DisabledAccount(t *testing.T) {
	fake := &fakeReader{account: domain.AccountInfo{Name: "Mas Hats", Status: domain.AccountDisabled, DisableReason: 3}}

	out := diagnosisText(t, fake)

	if !strings.Contains(out, "La cuenta está deshabilitada") || !strings.Contains(out, "problema con el pago") {
		t.Errorf("bloqueo de cuenta poco claro:\n%s", out)
	}
}

func TestFindingText_Others(t *testing.T) {
	limit := domain.Money{Cents: 1000}
	acc := domain.AccountInfo{SpendCap: &limit, AmountSpent: domain.Money{Cents: 1000}}
	cases := []struct {
		f    app.Finding
		want string
	}{
		{app.Finding{Kind: app.FindingSpendCapReached, Account: &acc}, "Se alcanzó el límite de gasto"},
		{app.Finding{Kind: app.FindingSpendCapNear, Account: &acc}, "Estás cerca del límite de gasto"},
		{app.Finding{Kind: app.FindingLearningLimited, AdSets: []string{"Frío", "Cálido"}}, "Aprendizaje limitado en 2 conjuntos activos: Frío, Cálido"},
		{app.Finding{Kind: app.FindingDeliveryRecommendation, Recommendation: &domain.Recommendation{Body: "Revisá el pago"}}, "Meta marca un error de entrega: Revisá el pago"},
		{app.Finding{Kind: app.FindingNoActiveCampaigns}, "No hay ninguna campaña activa"},
	}
	for _, tc := range cases {
		if got := findingText(tc.f); !strings.Contains(got, tc.want) {
			t.Errorf("findingText = %q, want contiene %q", got, tc.want)
		}
	}
}

func TestDiagnosis_ManyAdIssuesAreCapped(t *testing.T) {
	var issues []domain.AdIssue
	for i := 0; i < maxIssuesShown+3; i++ {
		issues = append(issues, domain.AdIssue{AdName: "a"})
	}
	fake := &fakeReader{account: domain.AccountInfo{Status: domain.AccountActive}, adIssues: issues}

	out := diagnosisText(t, fake)

	if strings.Count(out, "Anuncio «a»") != maxIssuesShown || !strings.Contains(out, "y 3 anuncios más con problemas") {
		t.Errorf("tope de anuncios mal aplicado:\n%s", out)
	}
}

func TestDiagnosis_ListsWhatCouldNotBeChecked(t *testing.T) {
	rep := app.AccountDiagnosis{
		Account:         domain.AccountInfo{Status: domain.AccountActive},
		ActiveCampaigns: -1, TotalCampaigns: -1,
		Unavailable: []string{"campañas", "historial de cambios"},
	}

	out := formatDiagnosis(rep)

	if !strings.Contains(out, "No pude revisar: campañas, historial de cambios") || strings.Contains(out, "Campañas publicando") {
		t.Errorf("faltantes mal informados:\n%s", out)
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

func TestDiagnosis_TruncatedTotalAndLookbackText(t *testing.T) {
	out := formatDiagnosis(app.AccountDiagnosis{
		Account:         domain.AccountInfo{Status: domain.AccountActive},
		ActiveCampaigns: 0, TotalCampaigns: 500, TotalTruncated: true,
		RecentChanges: []domain.Activity{{Description: "x"}},
	})
	if !strings.Contains(out, "Campañas publicando: 0 de 500 o más") {
		t.Errorf("total truncado:\n%s", out)
	}
	if !strings.Contains(out, "últimos 14 días") {
		t.Errorf("período del historial:\n%s", out)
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
