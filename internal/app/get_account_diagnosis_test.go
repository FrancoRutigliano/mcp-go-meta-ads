package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

var diagNow = time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC)

func healthyAccount() domain.AccountInfo {
	return domain.AccountInfo{Name: "Mas Hats", Status: domain.AccountActive}
}

func kindsOf(fs []Finding) []FindingKind {
	out := make([]FindingKind, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.Kind)
	}
	return out
}

func hasKind(fs []Finding, k FindingKind) bool {
	for _, f := range fs {
		if f.Kind == k {
			return true
		}
	}
	return false
}

func newDiag(f *fakeReader) *GetAccountDiagnosis {
	return NewGetAccountDiagnosisWithClock(f, fixedClock(diagNow))
}

func TestDiagnosis_HealthyAccountHasNoFindings(t *testing.T) {
	fake := &fakeReader{account: healthyAccount(), campaigns: []domain.Campaign{{ID: "c1", Status: domain.CampaignActive}}}

	d, err := newDiag(fake).Execute(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(d.Findings) != 0 || d.ActiveCampaigns != 1 || d.TotalCampaigns != 1 {
		t.Errorf("cuenta sana: %+v", d)
	}
	if !fake.gotSince.Equal(diagNow.AddDate(0, 0, -DiagnosisLookbackDays)) {
		t.Errorf("since = %v", fake.gotSince)
	}
}

func TestDiagnosis_AccountReadFailureFails(t *testing.T) {
	sentinel := domain.NewError(domain.KindUnauthorized, "meta.GetAccountInfo", errors.New("x"))

	_, err := newDiag(&fakeReader{accountErr: sentinel}).Execute(context.Background())
	if !errors.Is(err, sentinel) {
		t.Errorf("err = %v", err)
	}
}

func TestDiagnosis_InactiveAccountIsBlocker(t *testing.T) {
	acc := healthyAccount()
	acc.Status, acc.DisableReason = domain.AccountDisabled, 1

	d, _ := newDiag(&fakeReader{account: acc}).Execute(context.Background())

	if len(d.Findings) == 0 || d.Findings[0].Kind != FindingAccountInactive || d.Findings[0].Severity != SeverityBlocker {
		t.Errorf("findings = %v", kindsOf(d.Findings))
	}
}

func TestDiagnosis_SpendCap(t *testing.T) {
	limit := domain.Money{Cents: 1000}
	cases := []struct {
		spent int64
		want  FindingKind
		sev   Severity
	}{
		{1000, FindingSpendCapReached, SeverityBlocker},
		{850, FindingSpendCapNear, SeverityWarning},
	}
	for _, tc := range cases {
		acc := healthyAccount()
		acc.SpendCap, acc.AmountSpent = &limit, domain.Money{Cents: tc.spent}

		d, _ := newDiag(&fakeReader{account: acc}).Execute(context.Background())

		if !hasKind(d.Findings, tc.want) {
			t.Errorf("gastado %d: findings = %v, want %v", tc.spent, kindsOf(d.Findings), tc.want)
		}
	}

	acc := healthyAccount()
	acc.SpendCap, acc.AmountSpent = &limit, domain.Money{Cents: 500}
	d, _ := newDiag(&fakeReader{account: acc}).Execute(context.Background())
	if hasKind(d.Findings, FindingSpendCapNear) || hasKind(d.Findings, FindingSpendCapReached) {
		t.Errorf("50%% del límite no es un hallazgo: %v", kindsOf(d.Findings))
	}
}

// Todo pausado es un bloqueo, y se dice cuándo se apagó la última campaña.
func TestDiagnosis_NoActiveCampaignsPointsToLastChange(t *testing.T) {
	fake := &fakeReader{
		account:   healthyAccount(),
		campaigns: []domain.Campaign{{ID: "c1", Status: domain.CampaignPaused}, {ID: "c2", Status: domain.CampaignPaused}},
		activities: []domain.Activity{
			{Type: "update_campaign_run_status", ObjectName: "Vieja", Time: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)},
			{Type: "update_campaign_run_status", ObjectName: "Última", Time: time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)},
			{Type: "update_ad_run_status", ObjectName: "Un anuncio", Time: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)},
		},
	}

	d, _ := newDiag(fake).Execute(context.Background())

	if len(d.Findings) == 0 || d.Findings[0].Kind != FindingNoActiveCampaigns {
		t.Fatalf("findings = %v", kindsOf(d.Findings))
	}
	if lc := d.Findings[0].LastChange; lc == nil || lc.ObjectName != "Última" {
		t.Errorf("LastChange = %+v", d.Findings[0].LastChange)
	}
}

func TestDiagnosis_AdIssuesLearningAndDeliveryRecommendations(t *testing.T) {
	fake := &fakeReader{
		account:   healthyAccount(),
		campaigns: []domain.Campaign{{ID: "c1", Status: domain.CampaignActive}},
		adIssues:  []domain.AdIssue{{AdName: "Gorra", Summary: "Revisión rechazada"}},
		listedAdSets: []domain.AdSet{
			{Name: "Frío", EffectiveStatus: "ACTIVE", Learning: domain.LearningInfo{Status: domain.LearningLimited}},
			{Name: "Pausado", EffectiveStatus: "PAUSED", Learning: domain.LearningInfo{Status: domain.LearningLimited}},
		},
		recs: []domain.Recommendation{{Type: "DELIVERY_ERROR", Body: "x"}, {Type: "MUSIC"}},
	}

	d, _ := newDiag(fake).Execute(context.Background())

	for _, k := range []FindingKind{FindingAdIssue, FindingLearningLimited, FindingDeliveryRecommendation} {
		if !hasKind(d.Findings, k) {
			t.Errorf("falta %v en %v", k, kindsOf(d.Findings))
		}
	}
	for _, f := range d.Findings {
		if f.Kind == FindingLearningLimited && (len(f.AdSets) != 1 || f.AdSets[0] != "Frío") {
			t.Errorf("sólo cuentan los conjuntos activos: %v", f.AdSets)
		}
	}
	if len(d.Findings) != 3 {
		t.Errorf("MUSIC no es un problema de entrega: %v", kindsOf(d.Findings))
	}
}

func TestDiagnosis_BlockersComeFirst(t *testing.T) {
	fake := &fakeReader{
		account:   healthyAccount(),
		campaigns: []domain.Campaign{{ID: "c1", Status: domain.CampaignPaused}},
		adIssues:  []domain.AdIssue{{AdName: "Gorra"}},
	}

	d, _ := newDiag(fake).Execute(context.Background())

	if len(d.Findings) != 2 || d.Findings[0].Severity != SeverityBlocker {
		t.Errorf("findings = %+v", d.Findings)
	}
}

// Las lecturas secundarias que fallan se listan, no cortan el diagnóstico.
func TestDiagnosis_SecondaryFailuresAreListed(t *testing.T) {
	boom := domain.NewError(domain.KindUpstream, "meta", errors.New("boom"))
	fake := &fakeReader{
		account:       healthyAccount(),
		campaignsErr:  boom,
		adIssuesErr:   boom,
		activitiesErr: boom,
		listErr:       boom,
		recsErr:       boom,
	}

	d, err := newDiag(fake).Execute(context.Background())
	if err != nil {
		t.Fatalf("no debería fallar: %v", err)
	}
	if len(d.Unavailable) != 6 {
		t.Errorf("Unavailable = %v", d.Unavailable)
	}
	if hasKind(d.Findings, FindingNoActiveCampaigns) {
		t.Error("sin poder leer campañas no se puede afirmar que no haya activas")
	}
}

// El historial reciente excluye la facturación y va del más nuevo al más viejo.
func TestDiagnosis_RecentChanges(t *testing.T) {
	var acts []domain.Activity
	for i := 1; i <= 12; i++ {
		acts = append(acts, domain.Activity{Type: "update_ad_run_status", Time: time.Date(2026, 12, i, 0, 0, 0, 0, time.UTC)})
	}
	acts = append(acts, domain.Activity{Type: "ad_account_billing_charge", Time: time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC)})
	fake := &fakeReader{account: healthyAccount(), activities: acts}

	d, _ := newDiag(fake).Execute(context.Background())

	if len(d.RecentChanges) != maxRecentChanges {
		t.Fatalf("len = %d, want %d", len(d.RecentChanges), maxRecentChanges)
	}
	if d.RecentChanges[0].Time.Day() != 12 || d.RecentChanges[0].Type == "ad_account_billing_charge" {
		t.Errorf("primero = %+v", d.RecentChanges[0])
	}
}

// activeOnly imita el filtro effective_status=ACTIVE de Meta en el doble.
func activeOnly(cs []domain.Campaign) []domain.Campaign {
	var out []domain.Campaign
	for _, c := range cs {
		if c.Status == domain.CampaignActive {
			out = append(out, c)
		}
	}
	return out
}

// Las activas se cuentan con el filtro de Meta (estado efectivo), no recorriendo
// una lista que puede venir cortada.
func TestDiagnosis_ActiveCountUsesEffectiveFilter(t *testing.T) {
	fake := &fakeReader{account: healthyAccount(), campaigns: []domain.Campaign{{ID: "c1", Status: domain.CampaignActive}}}

	d, _ := newDiag(fake).Execute(context.Background())

	if d.ActiveCampaigns != 1 || !fake.gotCampaignQ.OnlyActive && fake.gotCampaignQ.Limit == 0 {
		t.Errorf("activas = %d", d.ActiveCampaigns)
	}
}

func TestDiagnosis_TruncatedCampaignListIsFlagged(t *testing.T) {
	cs := make([]domain.Campaign, objectiveLookupLimit)
	for i := range cs {
		cs[i] = domain.Campaign{Status: domain.CampaignPaused}
	}
	fake := &fakeReader{account: healthyAccount(), campaigns: cs}

	d, _ := newDiag(fake).Execute(context.Background())

	if !d.TotalTruncated || d.TotalCampaigns != objectiveLookupLimit {
		t.Errorf("total = %d truncado = %v", d.TotalCampaigns, d.TotalTruncated)
	}
}

// Período de gracia y pago pendiente todavía publican: son avisos, no bloqueos.
func TestDiagnosis_PaymentStatesAreWarnings(t *testing.T) {
	for _, st := range []domain.AccountStatus{domain.AccountInGracePeriod, domain.AccountPendingSettlement} {
		acc := healthyAccount()
		acc.Status = st
		fake := &fakeReader{account: acc, campaigns: []domain.Campaign{{Status: domain.CampaignActive}}}

		d, _ := newDiag(fake).Execute(context.Background())

		if len(d.Findings) != 1 || d.Findings[0].Kind != FindingAccountPayment || d.Findings[0].Severity != SeverityWarning {
			t.Errorf("estado %d: findings = %+v", st, d.Findings)
		}
	}
}
