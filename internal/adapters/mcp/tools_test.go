package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/guards"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

// noopWriter es un MetaWriter de prueba que registra la última escritura.
type noopWriter struct {
	copied    string
	targeting domain.Targeting
	audience  domain.NewAudience
	calls     int
	status    domain.CampaignStatus
	budget    domain.Budget
	err       error
}

func (w *noopWriter) UpdateCampaignBudget(_ context.Context, _ string, b domain.Budget) error {
	w.calls++
	w.budget = b
	return w.err
}

func (w *noopWriter) UpdateAdSetBudget(_ context.Context, _ string, b domain.Budget) error {
	w.calls++
	w.budget = b
	return w.err
}

func (w *noopWriter) UpdateCampaignStatus(_ context.Context, _ string, s domain.CampaignStatus) error {
	w.calls++
	w.status = s
	return w.err
}

func (w *noopWriter) UpdateAdSetStatus(_ context.Context, _ string, s domain.AdSetStatus) error {
	w.calls++
	w.status = s
	return w.err
}

func (w *noopWriter) CreateCustomAudience(_ context.Context, in domain.NewAudience) (string, error) {
	w.calls++
	w.audience = in
	return "120000000000001", nil
}

func (w *noopWriter) UpdateAdSetTargeting(_ context.Context, _ string, t domain.Targeting) error {
	w.calls++
	w.targeting = t
	return nil
}

func (w *noopWriter) UpdateAdStatus(_ context.Context, _ string, s domain.AdStatus) error {
	w.calls++
	w.status = s
	return w.err
}

type fakeReader struct {
	adCopy    domain.AdCopy
	adSetAds  []domain.Ad
	targeting domain.AdSetTargeting
	options   []domain.TargetingOption
	audiences []domain.AudienceInfo
	audience  domain.AudienceInfo
	sources   domain.AudienceSources
	campaigns []domain.Campaign
	campaign  domain.Campaign
	insights  []domain.Insight
	breakdown domain.AudienceBreakdown
	ads       []domain.AdInsight
	adSets    []domain.AdSet
	adSet     domain.AdSet
	ad        domain.Ad
	listed    []domain.AdSet
	adSetIns  []domain.AdSetInsight
	daily     []domain.DailyPoint
	recs      []domain.Recommendation
	score     *float64
	account   domain.AccountInfo
	adIssues  []domain.AdIssue
	acts      []domain.Activity
	err       error
}

func (f *fakeReader) GetAccountInfo(context.Context) (domain.AccountInfo, error) {
	return f.account, f.err
}

func (f *fakeReader) ListAdIssues(context.Context) ([]domain.AdIssue, error) {
	return f.adIssues, f.err
}

func (f *fakeReader) ListActivities(context.Context, time.Time) ([]domain.Activity, error) {
	return f.acts, f.err
}

func (f *fakeReader) GetRecommendations(context.Context) ([]domain.Recommendation, error) {
	return f.recs, f.err
}

func (f *fakeReader) GetOpportunityScore(context.Context) (*float64, error) {
	return f.score, f.err
}

func (f *fakeReader) ListAdSets(context.Context, domain.AdSetQuery) ([]domain.AdSet, error) {
	return f.listed, f.err
}

func (f *fakeReader) GetAdSetInsights(context.Context, domain.AdSetInsightQuery) ([]domain.AdSetInsight, error) {
	return f.adSetIns, f.err
}

func (f *fakeReader) GetDailyInsights(context.Context, domain.DailyQuery) (domain.DailySeries, error) {
	return domain.DailySeries{Points: f.daily}, f.err
}

func (f *fakeReader) ListCampaigns(_ context.Context, q domain.CampaignQuery) ([]domain.Campaign, error) {
	if !q.OnlyActive {
		return f.campaigns, f.err
	}
	var out []domain.Campaign
	for _, c := range f.campaigns {
		if c.Status == domain.CampaignActive {
			out = append(out, c)
		}
	}
	return out, f.err
}
func (f *fakeReader) GetInsights(context.Context, domain.InsightQuery) ([]domain.Insight, error) {
	return f.insights, f.err
}
func (f *fakeReader) GetAudienceBreakdown(context.Context, domain.AudienceQuery) (domain.AudienceBreakdown, error) {
	return f.breakdown, f.err
}
func (f *fakeReader) GetAdInsights(context.Context, domain.AdQuery) ([]domain.AdInsight, error) {
	return f.ads, f.err
}
func (f *fakeReader) GetAdSets(context.Context, string) ([]domain.AdSet, error) {
	return f.adSets, f.err
}
func (f *fakeReader) GetAdSet(context.Context, string) (domain.AdSet, error) {
	return f.adSet, f.err
}
func (f *fakeReader) ListAudiences(context.Context) ([]domain.AudienceInfo, error) {
	return f.audiences, f.err
}

func (f *fakeReader) GetCustomAudience(context.Context, string) (domain.AudienceInfo, error) {
	return f.audience, f.err
}

func (f *fakeReader) GetAudienceSources(context.Context) (domain.AudienceSources, error) {
	return f.sources, f.err
}

func (f *fakeReader) GetAdSetTargeting(context.Context, string) (domain.AdSetTargeting, error) {
	return f.targeting, f.err
}

func (f *fakeReader) SearchTargeting(context.Context, domain.TargetingSearch) ([]domain.TargetingOption, error) {
	return f.options, f.err
}

func (f *fakeReader) GetAd(context.Context, string) (domain.Ad, error) {
	return f.ad, f.err
}

func (f *fakeReader) GetAdCopy(context.Context, string) (domain.AdCopy, error) {
	return f.adCopy, f.err
}

func (f *fakeReader) ListAdSetAds(context.Context, string) ([]domain.Ad, error) {
	return f.adSetAds, f.err
}
func (f *fakeReader) GetCampaign(context.Context, string) (domain.Campaign, error) {
	return f.campaign, f.err
}

func th() domain.Thresholds        { return domain.DefaultThresholds() }
func su() domain.SufficiencyPolicy { return domain.DefaultSufficiency() }

func newRequest(args map[string]any) mcp.CallToolRequest {
	var req mcp.CallToolRequest
	req.Params.Arguments = args
	return req
}

// rawResultText es el texto tal cual lo devuelve la tool (el JSON entero).
func rawResultText(r *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range r.Content {
		if tc, ok := c.(mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// resultText devuelve lo que Duet le muestra a Franco: el mensaje del error o
// el resumen de una propuesta o confirmación. Para el resto, el JSON entero.
func resultText(r *mcp.CallToolResult) string {
	raw := rawResultText(r)
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Summary string `json:"summary"`
		} `json:"data"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return raw
	}
	if env.Error != nil {
		return env.Error.Message
	}
	if env.Data.Summary != "" {
		return env.Data.Summary
	}
	return raw
}

// dataOf decodifica el data de una respuesta correcta en out.
func dataOf(t *testing.T, r *mcp.CallToolResult, out any) {
	t.Helper()
	var env struct {
		OK   bool            `json:"ok"`
		Data json.RawMessage `json:"data"`
	}
	raw := rawResultText(r)
	if err := json.Unmarshal([]byte(raw), &env); err != nil || !env.OK {
		t.Fatalf("se esperaba ok=true con data: %s", raw)
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		t.Fatalf("data ilegible: %v: %s", err, env.Data)
	}
}

func TestCampaignsHandler_Success(t *testing.T) {
	fake := &fakeReader{campaigns: []domain.Campaign{
		{ID: "1", Name: "Ventas Q2", Status: domain.CampaignActive, Objective: "OUTCOME_SALES"},
	}}
	h := campaignsHandler(app.NewListCampaigns(fake))

	res, err := h(context.Background(), newRequest(map[string]any{"status": "active"}))
	if err != nil {
		t.Fatalf("handler returned go error: %v", err)
	}
	if res.IsError {
		t.Fatalf("expected success, got error result: %q", resultText(res))
	}
	if !strings.Contains(resultText(res), "Ventas Q2") {
		t.Errorf("missing campaign in output: %q", resultText(res))
	}
}

func TestCampaignsHandler_UpstreamErrorYieldsSpanishMessage(t *testing.T) {
	fake := &fakeReader{err: domain.NewError(domain.KindUnauthorized, "meta.ListCampaigns", errors.New("code=190 secret-token"))}
	h := campaignsHandler(app.NewListCampaigns(fake))

	res, err := h(context.Background(), newRequest(nil))
	if err != nil {
		t.Fatalf("handler returned go error: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected error result")
	}
	msg := resultText(res)
	if !strings.Contains(msg, "credencial") {
		t.Errorf("expected Spanish unauthorized message, got %q", msg)
	}
	if strings.Contains(msg, "secret-token") || strings.Contains(msg, "190") {
		t.Errorf("error message leaked technical detail: %q", msg)
	}
}

func TestInsightsHandler_DefaultPeriod(t *testing.T) {
	fake := &fakeReader{insights: []domain.Insight{
		{CampaignID: "1", CampaignName: "Ventas Q2", Metrics: domain.Metrics{Spend: 1000}},
	}}
	h := insightsHandler(app.NewGetInsights(fake, th(), su()))

	res, err := h(context.Background(), newRequest(nil))
	if err != nil {
		t.Fatalf("handler returned go error: %v", err)
	}
	if res.IsError {
		t.Fatalf("expected success, got: %q", resultText(res))
	}
	var got struct {
		Period    periodDTO    `json:"period"`
		Campaigns []insightDTO `json:"campaigns"`
	}
	dataOf(t, res, &got)
	if len(got.Campaigns) != 1 || got.Campaigns[0].CampaignID != "1" || got.Campaigns[0].Metrics.Spend != 1000 {
		t.Errorf("campañas inesperadas: %+v", got.Campaigns)
	}
	if got.Period.Since == "" || got.Period.Until == "" {
		t.Errorf("debería informar el período aplicado: %+v", got.Period)
	}
}

func TestInsightsHandler_IncompleteRangeRejected(t *testing.T) {
	fake := &fakeReader{}
	h := insightsHandler(app.NewGetInsights(fake, th(), su()))

	// Sólo 'since' sin 'until' → debe rechazar con mensaje claro, sin llamar a Meta.
	res, err := h(context.Background(), newRequest(map[string]any{"since": "2026-05-01"}))
	if err != nil {
		t.Fatalf("handler returned go error: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected error result for incomplete range")
	}
	if !strings.Contains(resultText(res), "ambas fechas") {
		t.Errorf("unexpected message: %q", resultText(res))
	}
}

func TestAudienceHandler_Success(t *testing.T) {
	v := 4.0
	fake := &fakeReader{breakdown: domain.AudienceBreakdown{
		Dimension: domain.DimensionAge,
		Segments: []domain.AudienceSegment{
			{Label: "25-34", Metrics: domain.Metrics{Spend: 1000, ROAS: &v}},
		},
	}}
	h := audienceHandler(app.NewGetAudienceBreakdown(fake, th(), su()))

	res, err := h(context.Background(), newRequest(map[string]any{"dimension": "age"}))
	if err != nil {
		t.Fatalf("handler returned go error: %v", err)
	}
	if res.IsError {
		t.Fatalf("expected success, got: %q", resultText(res))
	}
	var got struct {
		Dimension string       `json:"dimension"`
		Segments  []segmentDTO `json:"segments"`
	}
	dataOf(t, res, &got)
	if got.Dimension != "age" || len(got.Segments) != 1 || got.Segments[0].Label != "25-34" {
		t.Errorf("desglose inesperado: %+v", got)
	}
	if r := got.Segments[0].Metrics.ROAS; r == nil || *r != 4 {
		t.Errorf("ROAS inesperado: %v", r)
	}
}

func TestAudienceHandler_InvalidDimension(t *testing.T) {
	fake := &fakeReader{}
	h := audienceHandler(app.NewGetAudienceBreakdown(fake, th(), su()))

	res, _ := h(context.Background(), newRequest(map[string]any{"dimension": "country"}))
	if !res.IsError {
		t.Fatal("expected error result for invalid dimension")
	}
}

func TestFunnelHandler_Success(t *testing.T) {
	fake := &fakeReader{insights: []domain.Insight{
		{CampaignID: "1", CampaignName: "Ventas", Metrics: domain.Metrics{
			Impressions: 10000, LinkClicks: 500,
			LandingPageViews: pur(400), AddToCart: pur(50), InitiateCheckout: pur(20), Purchases: pur(8),
		}},
	}}
	h := funnelHandler(app.NewGetFunnel(fake))

	res, err := h(context.Background(), newRequest(nil))
	if err != nil {
		t.Fatalf("handler returned go error: %v", err)
	}
	if res.IsError {
		t.Fatalf("expected success, got: %q", resultText(res))
	}
	var got struct {
		Campaigns []funnelDTO `json:"campaigns"`
	}
	dataOf(t, res, &got)
	if len(got.Campaigns) != 1 {
		t.Fatalf("se esperaba un embudo: %+v", got)
	}
	f := got.Campaigns[0]
	if f.Leak == nil || f.Leak.To != "Agregar al carrito" || f.Leak.Hint == "" {
		t.Errorf("la mayor caída debería ser hacia el carrito, con explicación: %+v", f.Leak)
	}
	if last := f.Steps[len(f.Steps)-1]; last.Count == nil || *last.Count != 8 || last.RetentionPct == nil || *last.RetentionPct != 40 {
		t.Errorf("el último paso debería ser 8 compras (40%% del pago): %+v", last)
	}
}

func TestAdPerformanceHandler_Success(t *testing.T) {
	fake := &fakeReader{ads: []domain.AdInsight{
		{AdID: "a1", AdName: "Piluso Rafia", CampaignName: "Ventas", Metrics: domain.Metrics{Spend: 1000, ROAS: roas(5.0)}},
	}}
	h := adPerformanceHandler(app.NewGetAdPerformance(fake, th(), su()))

	res, err := h(context.Background(), newRequest(map[string]any{"campaign_id": "c1"}))
	if err != nil {
		t.Fatalf("handler returned go error: %v", err)
	}
	if res.IsError {
		t.Fatalf("expected success, got: %q", resultText(res))
	}
	out := resultText(res)
	if !strings.Contains(out, "Piluso Rafia") || !strings.Contains(out, "Ventas") {
		t.Errorf("ad performance output inesperado: %q", out)
	}
}

func TestProposeThenConfirm_Flow(t *testing.T) {
	fake := &fakeReader{campaign: domain.Campaign{ID: "1", Name: "Ventas", Status: domain.CampaignActive}}
	store := memstore.New()
	writer := &noopWriter{}

	propose := proposeCampaignStatusHandler(app.NewProposeCampaignStatus(fake, store))
	confirm := confirmActionHandler(app.NewConfirmProposal(store, fake, writer, passGate{}, nil))

	// 1) propose: no debe escribir, y devuelve un proposal_id.
	res, _ := propose(context.Background(), newRequest(map[string]any{"campaign_id": "1", "action": "pause"}))
	if res.IsError {
		t.Fatalf("propose falló: %q", resultText(res))
	}
	out := resultText(res)
	if writer.calls != 0 {
		t.Fatal("propose NO debe escribir en Meta")
	}
	// Extraer el proposal_id del texto (formato prop_...).
	idx := strings.Index(out, "prop_")
	if idx < 0 {
		t.Fatalf("no encontré proposal_id en: %q", out)
	}
	id := strings.Fields(out[idx:])[0]

	// 2) confirm: aplica el cambio.
	res2, _ := confirm(context.Background(), newRequest(map[string]any{"proposal_id": id, "recommendation_id": 1, "confirmed_by": "Mariana"}))
	if res2.IsError {
		t.Fatalf("confirm falló: %q", resultText(res2))
	}
	if writer.calls != 1 || writer.status != domain.CampaignPaused {
		t.Errorf("confirm no aplicó el cambio: %+v", writer)
	}
	if !strings.Contains(resultText(res2), "Hecho") {
		t.Errorf("confirmación inesperada: %q", resultText(res2))
	}
}

// Principio II: confirmar sin un propose previo válido debe fallar.
func TestConfirm_WithoutProposeRejected(t *testing.T) {
	confirm := confirmActionHandler(app.NewConfirmProposal(memstore.New(), &fakeReader{}, &noopWriter{}, passGate{}, nil))
	res, _ := confirm(context.Background(), newRequest(map[string]any{"proposal_id": "prop_inventado"}))
	if !res.IsError {
		t.Fatal("confirmar un id inexistente debe dar error")
	}
}

func TestToolBuilders_HaveExpectedNames(t *testing.T) {
	cases := map[string]string{
		"get_campaigns":           campaignsTool().Name,
		"get_campaigns_insights":  insightsTool().Name,
		"get_audience_breakdown":  audienceTool().Name,
		"get_conversion_funnel":   funnelTool().Name,
		"get_ad_performance":      adPerformanceTool().Name,
		"get_budgets":             budgetsTool().Name,
		"get_adset_performance":   adSetPerformanceTool().Name,
		"get_daily_trend":         dailyTrendTool().Name,
		"get_recommendations":     recommendationsTool().Name,
		"get_account_diagnosis":   diagnosisTool().Name,
		"propose_campaign_status": proposeCampaignStatusTool().Name,
		"propose_budget":          proposeBudgetTool().Name,
		"confirm_action":          confirmActionTool().Name,
	}
	for want, got := range cases {
		if got != want {
			t.Errorf("tool name = %q, want %q", got, want)
		}
	}
}

func TestNewServer_BuildsWithAllUseCases(t *testing.T) {
	fake := &fakeReader{}
	store := memstore.New()
	srv := NewServer("test", "0.0.0", Deps{
		ListCampaigns:    app.NewListCampaigns(fake),
		Insights:         app.NewGetInsights(fake, th(), su()),
		Audience:         app.NewGetAudienceBreakdown(fake, th(), su()),
		Funnel:           app.NewGetFunnel(fake),
		AdPerformance:    app.NewGetAdPerformance(fake, th(), su()),
		AdSetPerf:        app.NewGetAdSetPerformance(fake, th(), su()),
		DailyTrend:       app.NewGetDailyTrend(fake),
		Recommend:        app.NewGetRecommendations(fake),
		Diagnosis:        app.NewGetAccountDiagnosis(fake),
		Budgets:          app.NewGetBudgets(fake),
		ProposeStatus:    app.NewProposeCampaignStatus(fake, store),
		ProposeEntity:    app.NewProposeEntityStatus(fake, store),
		Audiences:        app.NewGetAudiences(fake),
		ProposeAudience:  app.NewProposeAudience(fake, store, "act_331498724"),
		AdSetTargeting:   app.NewGetAdSetTargeting(fake),
		SearchTargeting:  app.NewSearchTargeting(fake),
		ProposeTargeting: app.NewProposeTargeting(fake, store, "act_331498724"),
		ProposeDuplicate: app.NewProposeDuplicate(fake, store),
		ProposeBudget:    app.NewProposeBudget(fake, store, domain.DefaultGuardrails(), th(), su()),
		Confirm:          app.NewConfirmProposal(store, fake, &noopWriter{}, passGate{}, nil),
	})
	if srv == nil {
		t.Fatal("NewServer devolvió nil")
	}
}

func TestInsightsHandler_MalformedDateRejected(t *testing.T) {
	fake := &fakeReader{}
	h := insightsHandler(app.NewGetInsights(fake, th(), su()))

	res, _ := h(context.Background(), newRequest(map[string]any{"since": "ayer", "until": "hoy"}))
	if !res.IsError {
		t.Fatal("expected error result for malformed dates")
	}
}

// Principio II: confirm_action debe ser la única tool marcada como destructiva.
// Cualquier propose_* que se anote como destructiva sería una señal equivocada
// para el cliente MCP.
func TestOnlyConfirmActionIsDestructive(t *testing.T) {
	tools := []mcp.Tool{
		campaignsTool(), insightsTool(), audienceTool(), funnelTool(), adPerformanceTool(), budgetsTool(),
		proposeCampaignStatusTool(), proposeBudgetTool(), confirmActionTool(),
		getAudiencesTool(), proposeAudienceTool(), proposeAdSetStatusTool(), proposeAdStatusTool(),
		getAdSetTargetingTool(), searchTargetingTool(), proposeAudienceChangeTool(), proposeDuplicateTool(),
	}

	for _, tool := range tools {
		destructive := tool.Annotations.DestructiveHint != nil && *tool.Annotations.DestructiveHint
		if tool.Name == "confirm_action" {
			if !destructive {
				t.Error("confirm_action debe estar anotada como destructiva")
			}
			continue
		}
		if destructive {
			t.Errorf("%s no debería estar anotada como destructiva", tool.Name)
		}
	}
}

func TestProposeBudgetHandler_ProposesWithoutWriting(t *testing.T) {
	fake := &fakeReader{campaign: domain.Campaign{
		ID: "c1", Name: "Ventas", Status: domain.CampaignActive,
		Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(3000)},
	}}
	store := memstore.New()
	h := proposeBudgetHandler(app.NewProposeBudget(fake, store, domain.DefaultGuardrails(), th(), su()))

	res, _ := h(context.Background(), newRequest(map[string]any{
		"campaign_id": "c1",
		"amount_ars":  5000.0,
	}))

	if res.IsError {
		t.Fatalf("no esperaba error: %+v", res)
	}
	text := resultText(res)
	for _, want := range []string{"todavía no cambié nada", "$3.000", "$5.000", "confirm_action"} {
		if !strings.Contains(text, want) {
			t.Errorf("la propuesta debería mencionar %q, vino: %s", want, text)
		}
	}
}

func TestProposeBudgetHandler_RequiresAChange(t *testing.T) {
	fake := &fakeReader{}
	h := proposeBudgetHandler(app.NewProposeBudget(fake, memstore.New(), domain.DefaultGuardrails(), th(), su()))

	res, _ := h(context.Background(), newRequest(map[string]any{"campaign_id": "c1"}))

	if !res.IsError {
		t.Fatal("sin monto ni porcentaje debería ser error")
	}
}

func TestProposeBudgetHandler_GuardrailMessageIsHuman(t *testing.T) {
	fake := &fakeReader{campaign: domain.Campaign{
		ID: "c1", Name: "Ventas", Status: domain.CampaignActive,
		Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(1000)},
	}}
	h := proposeBudgetHandler(app.NewProposeBudget(fake, memstore.New(), domain.DefaultGuardrails(), th(), su()))

	res, _ := h(context.Background(), newRequest(map[string]any{
		"campaign_id": "c1",
		"amount_ars":  15000.0, // 15x: excede el factor de 3x
	}))

	if !res.IsError {
		t.Fatal("un salto de 15x debería rechazarse")
	}
	if text := resultText(res); !strings.Contains(text, "$3.000") {
		t.Errorf("el mensaje debería decir el máximo admitido, vino: %s", text)
	}
}

func TestBudgetsHandler_AdSetLevelListsThem(t *testing.T) {
	fake := &fakeReader{
		campaign: domain.Campaign{ID: "c1", Name: "Ventas", Status: domain.CampaignActive},
		adSets: []domain.AdSet{
			{ID: "as1", Name: "Público frío", Status: domain.CampaignActive, CampaignID: "c1",
				Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(1500)}},
			{ID: "as2", Name: "Remarketing", Status: domain.CampaignPaused, CampaignID: "c1",
				Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(800)}},
		},
	}
	h := budgetsHandler(app.NewGetBudgets(fake))

	res, _ := h(context.Background(), newRequest(map[string]any{"campaign_id": "c1"}))

	if res.IsError {
		t.Fatalf("no esperaba error: %s", resultText(res))
	}
	var got budgetsDTO
	dataOf(t, res, &got)
	if got.Level != "adset" || len(got.AdSets) != 2 || got.Campaign != nil {
		t.Fatalf("debería listar los dos conjuntos a nivel conjunto: %+v", got)
	}
	if a := got.AdSets[0]; a.ID != "as1" || a.Budget == nil || a.Budget.Amount != 1500 {
		t.Errorf("primer conjunto inesperado: %+v", a)
	}
	if a := got.AdSets[1]; a.Status != "PAUSED" || a.Budget.Amount != 800 {
		t.Errorf("segundo conjunto inesperado: %+v", a)
	}
	// Sólo el conjunto activo cuenta como gasto comprometido.
	if got.TotalDaily != 1500 {
		t.Errorf("el total diario debería ser 1500, vino %v", got.TotalDaily)
	}
}

func TestBudgetsHandler_CampaignLevel(t *testing.T) {
	fake := &fakeReader{campaign: domain.Campaign{
		ID: "c1", Name: "Ventas", Status: domain.CampaignActive,
		Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(3000)},
	}}
	h := budgetsHandler(app.NewGetBudgets(fake))

	res, _ := h(context.Background(), newRequest(map[string]any{"campaign_id": "c1"}))

	var got budgetsDTO
	dataOf(t, res, &got)
	if got.Level != "campaign" || got.Campaign == nil || got.Campaign.Amount != 3000 {
		t.Errorf("salida inesperada: %+v", got)
	}
	// $3.000/día ≈ $90.000/mes.
	if got.MonthlyProjection != 90000 {
		t.Errorf("debería proyectar 90000 por mes, vino %v", got.MonthlyProjection)
	}
}

func TestProposeBudgetHandler_LevelMismatchListsAdSets(t *testing.T) {
	// El caso más importante de UX: pedir el cambio en la campaña cuando la plata
	// está en los conjuntos no deja al usuario sin salida (FR-008).
	fake := &fakeReader{
		campaign: domain.Campaign{ID: "c1", Name: "Ventas", Status: domain.CampaignActive},
		adSets: []domain.AdSet{
			{ID: "as1", Name: "Público frío", Status: domain.CampaignActive, CampaignID: "c1",
				Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(1500)}},
		},
	}
	h := proposeBudgetHandler(app.NewProposeBudget(fake, memstore.New(), domain.DefaultGuardrails(), th(), su()))

	res, _ := h(context.Background(), newRequest(map[string]any{
		"campaign_id": "c1",
		"amount_ars":  5000.0,
	}))

	if !res.IsError {
		t.Fatal("debería rechazarse: el presupuesto está en los conjuntos")
	}
	text := resultText(res)
	for _, want := range []string{"Público frío", "as1", "adset_id"} {
		if !strings.Contains(text, want) {
			t.Errorf("el mensaje debería guiar al usuario con %q, vino: %s", want, text)
		}
	}
}

func TestProposeBudgetHandler_AdSetProposal(t *testing.T) {
	fake := &fakeReader{
		campaign: domain.Campaign{ID: "c1", Name: "Ventas", Status: domain.CampaignActive},
		adSet: domain.AdSet{
			ID: "as1", Name: "Público frío", Status: domain.CampaignActive, CampaignID: "c1",
			Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(1500)},
		},
	}
	h := proposeBudgetHandler(app.NewProposeBudget(fake, memstore.New(), domain.DefaultGuardrails(), th(), su()))

	res, _ := h(context.Background(), newRequest(map[string]any{
		"campaign_id":    "c1",
		"adset_id":       "as1",
		"percent_change": 30.0,
	}))

	if res.IsError {
		t.Fatalf("no esperaba error: %s", resultText(res))
	}
	text := resultText(res)
	for _, want := range []string{"conjunto de anuncios", "Público frío", "Ventas", "$1.500", "$1.950", "+30%"} {
		if !strings.Contains(text, want) {
			t.Errorf("la propuesta debería mencionar %q, vino: %s", want, text)
		}
	}
}

func TestProposeBudgetHandler_ShowsPerformanceContext(t *testing.T) {
	roas := 6.39
	purchases := int64(22)
	fake := &fakeReader{
		campaign: domain.Campaign{
			ID: "c1", Name: "Ventas", Status: domain.CampaignActive,
			Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(3000)},
		},
		insights: []domain.Insight{{
			CampaignID: "c1", CampaignName: "Ventas",
			Metrics: domain.Metrics{
				Spend: 10000, Impressions: 50000, Clicks: 800, LinkClicks: 600,
				ROAS: &roas, Purchases: &purchases,
			},
		}},
	}
	h := proposeBudgetHandler(app.NewProposeBudget(fake, memstore.New(), domain.DefaultGuardrails(), th(), su()))

	res, _ := h(context.Background(), newRequest(map[string]any{
		"campaign_id": "c1", "amount_ars": 5000.0,
	}))

	text := resultText(res)
	for _, want := range []string{"Rendimiento", "6.39x", "✅", "mínimo de 2x"} {
		if !strings.Contains(text, want) {
			t.Errorf("la propuesta debería mostrar %q, vino: %s", want, text)
		}
	}
}

func TestProposeBudgetHandler_WarnsOnLowROAS(t *testing.T) {
	roas := 0.9
	purchases := int64(20)
	fake := &fakeReader{
		campaign: domain.Campaign{
			ID: "c1", Name: "Ventas", Status: domain.CampaignActive,
			Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(3000)},
		},
		insights: []domain.Insight{{
			CampaignID: "c1",
			Metrics: domain.Metrics{
				Spend: 10000, Impressions: 50000, Clicks: 800, LinkClicks: 600,
				ROAS: &roas, Purchases: &purchases,
			},
		}},
	}
	h := proposeBudgetHandler(app.NewProposeBudget(fake, memstore.New(), domain.DefaultGuardrails(), th(), su()))

	res, _ := h(context.Background(), newRequest(map[string]any{
		"campaign_id": "c1", "amount_ars": 5000.0,
	}))

	if res.IsError {
		t.Fatal("advertir no es bloquear: la propuesta debe armarse igual")
	}
	if text := resultText(res); !strings.Contains(text, "por debajo del mínimo de 2x") {
		t.Errorf("debería advertir el bajo rendimiento, vino: %s", text)
	}
}

func TestProposeBudgetHandler_WarnsOnInsufficientData(t *testing.T) {
	fake := &fakeReader{
		campaign: domain.Campaign{
			ID: "c1", Name: "Ventas", Status: domain.CampaignActive,
			Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(3000)},
		},
		// Sin insights: no hay actividad sobre la cual apoyarse.
	}
	h := proposeBudgetHandler(app.NewProposeBudget(fake, memstore.New(), domain.DefaultGuardrails(), th(), su()))

	res, _ := h(context.Background(), newRequest(map[string]any{
		"campaign_id": "c1", "amount_ars": 5000.0,
	}))

	if res.IsError {
		t.Fatal("la falta de datos no debe bloquear la propuesta")
	}
	if text := resultText(res); !strings.Contains(text, "Sin actividad registrada") {
		t.Errorf("debería declarar que no hay datos, vino: %s", text)
	}
}

// passGate deja pasar todo: estos tests prueban la mecánica propose/confirm.
type passGate struct{}

func (passGate) Authorize(_ context.Context, id int64, _ guards.Change) (registry.Recommendation, error) {
	return registry.Recommendation{ID: id}, nil
}
func (passGate) Release(context.Context, registry.Recommendation, domain.Money) error { return nil }
func (passGate) LogExecution(context.Context, *int64, string, any, any, error)        {}

func TestConfirmErrorMessageShowsGuardCode(t *testing.T) {
	cases := map[error]string{
		fmt.Errorf("x: %w", registry.ErrDailyCapMissing): "daily_cap_missing",
		registry.ErrNotApproved:                          "not_approved",
		app.ErrRegistryOff:                               "DATABASE_URL",
		registry.ErrConflict:                             "al mismo tiempo",
	}
	for err, want := range cases {
		if got := confirmErrorMessage(err); !strings.Contains(got, want) {
			t.Errorf("%v → %q, quería %q", err, got, want)
		}
	}
}

func TestConfirmRequiresRecommendationIDParam(t *testing.T) {
	fake := &fakeReader{campaign: domain.Campaign{ID: "1", Name: "Ventas", Status: domain.CampaignActive}}
	store := memstore.New()
	propose := proposeCampaignStatusHandler(app.NewProposeCampaignStatus(fake, store))
	confirm := confirmActionHandler(app.NewConfirmProposal(store, fake, &noopWriter{}, passGate{}, nil))
	res, _ := propose(context.Background(), newRequest(map[string]any{"campaign_id": "1", "action": "pause"}))
	out := resultText(res)
	id := strings.Fields(out[strings.Index(out, "prop_"):])[0]

	res2, _ := confirm(context.Background(), newRequest(map[string]any{"proposal_id": id}))

	if !res2.IsError {
		t.Fatal("sin recommendation_id no se ejecuta")
	}
}

func (w *noopWriter) UpdateAdCopy(_ context.Context, id string, c domain.CopyChange) (string, error) {
	w.calls++
	w.copied = "copy:" + id + ":" + c.MainValue()
	return "120000000000300", w.err
}

func (w *noopWriter) CopyAd(_ context.Context, id, dest string) (string, error) {
	w.calls++
	w.copied = "ad:" + id + "->" + dest
	return "120000000000010", w.err
}

func (w *noopWriter) CreateCampaign(_ context.Context, name string) (string, error) {
	w.calls++
	w.copied = "campaign:" + name
	return "120000000000100", w.err
}

func (w *noopWriter) CreateAdSet(_ context.Context, in domain.NewAdSet) (string, error) {
	w.calls++
	w.copied = "adset-in:" + in.CampaignID
	return "120000000000200", w.err
}

func (w *noopWriter) UploadAdImage(_ context.Context, name string, _ []byte) (string, error) {
	w.calls++
	return "hash-" + name, w.err
}

func (w *noopWriter) UploadAdVideo(context.Context, string, string) (string, error) {
	w.calls++
	return "990000000000001", w.err
}

func (w *noopWriter) VideoStatus(context.Context, string) (string, error) { return "ready", nil }

func (w *noopWriter) CreateAd(_ context.Context, ad domain.NewAd) (string, error) {
	w.calls++
	w.copied = "new-ad-in:" + ad.AdSetID
	return "120000000000400", w.err
}

func (w *noopWriter) CopyAdSet(_ context.Context, id, dest string) (string, error) {
	w.calls++
	w.copied = "adset:" + id + "->" + dest
	return "120000000000020", w.err
}
