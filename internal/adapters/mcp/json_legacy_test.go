package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

// Las tools que antes respondían texto ahora responden el sobre JSON
// (DECISIONES.md #52): estas pruebas fijan ese contrato.

func errorOf(t *testing.T, raw string) (code, message string) {
	t.Helper()
	var env envelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatalf("respuesta no es JSON: %q", raw)
	}
	if env.OK || env.Error == nil {
		t.Fatalf("se esperaba ok=false con error: %s", raw)
	}
	return env.Error.Code, env.Error.Message
}

func TestLegacyError_KeepsSpanishMessageAndAddsCode(t *testing.T) {
	fake := &fakeReader{err: domain.NewError(domain.KindUnauthorized, "meta.ListCampaigns", errors.New("code=190 secret-token"))}
	res, _ := campaignsHandler(app.NewListCampaigns(fake))(context.Background(), newRequest(nil))

	code, msg := errorOf(t, rawResultText(res))
	if !res.IsError || code != "unauthorized" || !strings.Contains(msg, "credencial") {
		t.Errorf("error inesperado: isError=%v code=%q msg=%q", res.IsError, code, msg)
	}
	if strings.Contains(rawResultText(res), "secret-token") {
		t.Errorf("no debe filtrar el detalle técnico: %s", rawResultText(res))
	}
}

func TestLegacyBadArgument_IsInvalidInput(t *testing.T) {
	res, _ := insightsHandler(app.NewGetInsights(&fakeReader{}, th(), su()))(context.Background(),
		newRequest(map[string]any{"since": "2026-05-01"}))

	code, msg := errorOf(t, rawResultText(res))
	if code != "invalid_input" || !strings.Contains(msg, "ambas fechas") {
		t.Errorf("code=%q msg=%q", code, msg)
	}
}

func TestCampaigns_ReturnsStructuredList(t *testing.T) {
	fake := &fakeReader{campaigns: []domain.Campaign{
		{ID: "1", Name: "Ventas Q2", Status: domain.CampaignActive, Objective: "OUTCOME_SALES",
			Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(5000)}},
	}}
	res, _ := campaignsHandler(app.NewListCampaigns(fake))(context.Background(), newRequest(nil))

	var got struct {
		Count     int           `json:"count"`
		Truncated bool          `json:"truncated"`
		Campaigns []campaignDTO `json:"campaigns"`
	}
	dataOf(t, res, &got)
	if got.Count != 1 || got.Truncated || got.Campaigns[0].Status != "ACTIVE" || got.Campaigns[0].Budget.Amount != 5000 {
		t.Errorf("campañas inesperadas: %+v", got)
	}
}

// proposalData decodifica una respuesta propose_*.
type proposalData struct {
	ProposalID string    `json:"proposal_id"`
	Kind       string    `json:"kind"`
	TargetID   string    `json:"target_id"`
	ExpiresAt  time.Time `json:"expires_at"`
	Summary    string    `json:"summary"`
	NextStep   string    `json:"next_step"`
	Detail     struct {
		ApproveAs    approveAsDTO `json:"approve_as"`
		AmountBefore float64      `json:"amount_before"`
		AmountAfter  float64      `json:"amount_after"`
		Monthly      float64      `json:"monthly_projection"`
		Before       string       `json:"before"`
		After        string       `json:"after"`
	} `json:"detail"`
}

func TestProposeBudget_TellsWhatToApprove(t *testing.T) {
	fake := &fakeReader{campaign: domain.Campaign{
		ID: "c1", Name: "Ventas", Status: domain.CampaignActive,
		Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(3000)},
	}}
	h := proposeBudgetHandler(app.NewProposeBudget(fake, memstore.New(), domain.DefaultGuardrails(), th(), su()))

	res, _ := h(context.Background(), newRequest(map[string]any{"campaign_id": "c1", "amount_ars": 5000.0}))

	var got proposalData
	dataOf(t, res, &got)
	if got.ProposalID == "" || got.Kind != "budget" || got.TargetID != "c1" || got.ExpiresAt.IsZero() {
		t.Errorf("propuesta inesperada: %+v", got)
	}
	if got.Detail.AmountBefore != 3000 || got.Detail.AmountAfter != 5000 || got.Detail.Monthly != 150000 {
		t.Errorf("montos inesperados: %+v", got.Detail)
	}
	want := approveAsDTO{TargetType: "campaign", TargetID: "c1", Type: "budget_up", Variable: "budget", MainValue: "5000.00"}
	a := got.Detail.ApproveAs
	if a.TargetType != want.TargetType || a.TargetID != want.TargetID || a.Type != want.Type ||
		a.Variable != want.Variable || a.MainValue != want.MainValue || a.CostEstimate == nil || *a.CostEstimate != 2000 {
		t.Errorf("approve_as = %+v, se esperaba %+v con costo 2000", a, want)
	}
	if !strings.Contains(got.Summary, "todavía no cambié nada") || !strings.Contains(got.NextStep, "confirm_action") {
		t.Errorf("faltan el resumen o el paso siguiente: %+v", got)
	}
}

func TestProposeCampaignPause_ApprovesAsPauseWithoutCost(t *testing.T) {
	fake := &fakeReader{campaign: domain.Campaign{ID: "c1", Name: "Ventas", Status: domain.CampaignActive}}
	h := proposeCampaignStatusHandler(app.NewProposeCampaignStatus(fake, memstore.New()))

	res, _ := h(context.Background(), newRequest(map[string]any{"campaign_id": "c1", "action": "pause"}))

	var got proposalData
	dataOf(t, res, &got)
	a := got.Detail.ApproveAs
	if got.Kind != "campaign_status" || a.Type != "pause" || a.Variable != "status" || a.TargetType != "campaign" || a.CostEstimate != nil {
		t.Errorf("propuesta inesperada: %+v", got)
	}
	if got.Detail.Before != string(domain.CampaignActive) || got.Detail.After != string(domain.CampaignPaused) {
		t.Errorf("antes/después inesperado: %+v", got.Detail)
	}
}

// Error del 27/12: con el presupuesto en el conjunto, activar la campaña no
// armaba la recomendación a aprobar.
func TestProposeCampaignActivate_WithAdSetBudgetCanBeApproved(t *testing.T) {
	fake := &fakeReader{
		campaign: domain.Campaign{ID: "c1", Name: "Remarketing", Status: domain.CampaignPaused},
		listed: []domain.AdSet{{ID: "s1", CampaignID: "c1", Status: domain.CampaignActive,
			Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(6000)}}},
	}
	h := proposeCampaignStatusHandler(app.NewProposeCampaignStatus(fake, memstore.New()))

	res, _ := h(context.Background(), newRequest(map[string]any{"campaign_id": "c1", "action": "activate"}))

	var got proposalData
	dataOf(t, res, &got)
	a := got.Detail.ApproveAs
	if a.Type != "activate" || a.TargetType != "campaign" || a.TargetID != "c1" || a.CostEstimate == nil || *a.CostEstimate != 6000 {
		t.Errorf("approve_as = %+v, se esperaba activar c1 con costo 6000", a)
	}
	if !strings.Contains(got.Summary, "$6.000 por día") {
		t.Errorf("el resumen tiene que decir cuánto puede gastar: %q", got.Summary)
	}
}

func TestClassify_PartialOrUncertainWriteIsNotRetryable(t *testing.T) {
	cases := map[error]string{
		domain.ErrCopyPartial:       "partial_write",
		domain.ErrCampaignPartial:   "partial_write",
		domain.ErrCopyUncertain:     "outcome_uncertain",
		domain.ErrCampaignUncertain: "outcome_uncertain",
	}
	for sentinel, want := range cases {
		err := domain.NewError(domain.KindUpstream, "meta.CopyAdSet", fmt.Errorf("%w: timeout", sentinel))
		if code, _ := classify(err); code != want {
			t.Errorf("%v: code = %q, se esperaba %q", sentinel, code, want)
		}
	}
}

func TestProposal_WithoutApprovalIsAnError(t *testing.T) {
	// Activar sin saber el gasto diario no se puede aprobar: no se devuelve una
	// propuesta que después no se podría confirmar.
	p := domain.Proposal{ID: "prop_x", Kind: domain.ProposalCampaignStatus, CampaignID: "c1",
		Before: string(domain.CampaignPaused), After: string(domain.CampaignActive)}

	res := jsonProposal(p, statusDetail(p), "resumen")

	code, msg := errorOf(t, rawResultText(res))
	if !res.IsError || code == "" || !strings.Contains(msg, "no se podría confirmar") {
		t.Errorf("isError=%v code=%q msg=%q", res.IsError, code, msg)
	}
}

func TestEmptyReads_SerializeEmptyListsNotNull(t *testing.T) {
	ctx := context.Background()
	reader := &fakeReader{}
	checks := []struct {
		name string
		res  func() string
		key  string
	}{
		{"get_campaigns", func() string {
			r, _ := campaignsHandler(app.NewListCampaigns(reader))(ctx, newRequest(nil))
			return rawResultText(r)
		}, `"campaigns":[]`},
		{"get_campaigns_insights", func() string {
			r, _ := insightsHandler(app.NewGetInsights(reader, th(), su()))(ctx, newRequest(nil))
			return rawResultText(r)
		}, `"campaigns":[]`},
		{"get_ad_performance", func() string {
			r, _ := adPerformanceHandler(app.NewGetAdPerformance(reader, th(), su()))(ctx, newRequest(nil))
			return rawResultText(r)
		}, `"ads":[]`},
		{"get_conversion_funnel", func() string {
			r, _ := funnelHandler(app.NewGetFunnel(reader))(ctx, newRequest(nil))
			return rawResultText(r)
		}, `"campaigns":[]`},
		{"get_audiences", func() string {
			r, _ := getAudiencesHandler(app.NewGetAudiences(reader))(ctx, newRequest(nil))
			return rawResultText(r)
		}, `"audiences":[]`},
	}
	for _, c := range checks {
		if raw := c.res(); !strings.Contains(raw, c.key) {
			t.Errorf("%s: se esperaba %s en %s", c.name, c.key, raw)
		}
	}
}

func TestMetrics_MissingValuesAreNullNotZero(t *testing.T) {
	b, err := json.Marshal(toMetricsDTO(domain.Metrics{Spend: 10}))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"roas":null`, `"cpa":null`, `"purchases":null`, `"add_to_cart":null`} {
		if !strings.Contains(string(b), key) {
			t.Errorf("falta %s en %s", key, b)
		}
	}
}

func TestFunnel_NoRetentionAfterZeroOrUnknownStep(t *testing.T) {
	steps := funnelSteps([]app.FunnelStep{
		{Name: "Impresiones", Count: 100, Known: true},
		{Name: "Clics", Count: 0, Known: true},
		{Name: "Vistas de página", Count: 0, Known: true},
		{Name: "Agregar al carrito", Known: false},
	})
	if steps[0].RetentionPct != nil || steps[1].RetentionPct == nil || *steps[1].RetentionPct != 0 {
		t.Errorf("primer paso sin retención; segundo 0%%: %+v %+v", steps[0], steps[1])
	}
	if steps[2].RetentionPct != nil {
		t.Errorf("después de un paso en 0 la retención no se calcula: %+v", steps[2])
	}
	if steps[3].Count != nil {
		t.Errorf("un paso que el píxel no registra va en null: %+v", steps[3])
	}
}

func TestDelivery_NoLastEditIsNull(t *testing.T) {
	d := toDeliveryDTO(domain.AdSet{Learning: domain.LearningInfo{Status: domain.LearningInProgress}})
	if d.Learning.LastSignificantEdit != nil {
		t.Errorf("sin fecha de Meta debe ir null: %+v", d.Learning)
	}
}
