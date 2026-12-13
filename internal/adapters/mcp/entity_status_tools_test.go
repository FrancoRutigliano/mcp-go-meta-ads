package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

func entityReader() *fakeReader {
	return &fakeReader{
		campaign: domain.Campaign{ID: "101", Name: "Ventas", Status: domain.CampaignActive,
			Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.Money{Cents: 800_000}}},
		adSet: domain.AdSet{ID: "201", Name: "Mujeres 25-45", Status: domain.CampaignActive, CampaignID: "101"},
		ad:    domain.Ad{ID: "301", Name: "Video sombreros", Status: domain.CampaignPaused, AdSetID: "201", CampaignID: "101"},
	}
}

func proposalIDFrom(t *testing.T, out string) string {
	t.Helper()
	idx := strings.Index(out, "prop_")
	if idx < 0 {
		t.Fatalf("no encontré proposal_id en: %q", out)
	}
	return strings.Fields(out[idx:])[0]
}

func TestProposeAdSetStatus_ThenConfirm(t *testing.T) {
	fake := entityReader()
	store := memstore.New()
	writer := &noopWriter{}
	uc := app.NewProposeEntityStatus(fake, store)

	res, _ := proposeAdSetStatusHandler(uc)(context.Background(), newRequest(map[string]any{"adset_id": "201", "action": "pause"}))
	out := resultText(res)
	if res.IsError || writer.calls != 0 {
		t.Fatalf("propose tiene que responder sin escribir: %q", out)
	}
	for _, want := range []string{"conjunto de anuncios", "Mujeres 25-45", "Ventas", "activo", "pausado", "confirm_action"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en: %q", want, out)
		}
	}

	confirm := confirmActionHandler(app.NewConfirmProposal(store, fake, writer, passGate{}, nil))
	res2, _ := confirm(context.Background(), newRequest(map[string]any{"proposal_id": proposalIDFrom(t, out), "recommendation_id": 1}))
	if res2.IsError || writer.calls != 1 || writer.status != domain.CampaignPaused {
		t.Fatalf("confirm no aplicó: %q %+v", resultText(res2), writer)
	}
	if got := resultText(res2); !strings.Contains(got, "El conjunto de anuncios \"Mujeres 25-45\" pasó de activo a pausado") {
		t.Errorf("confirmación inesperada: %q", got)
	}
}

func TestProposeAdStatus_ActivationShowsDailyCost(t *testing.T) {
	res, _ := proposeAdStatusHandler(app.NewProposeEntityStatus(entityReader(), memstore.New()))(
		context.Background(), newRequest(map[string]any{"ad_id": "301", "action": "activate"}))
	out := resultText(res)
	if res.IsError {
		t.Fatalf("propose falló: %q", out)
	}
	for _, want := range []string{"anuncio", "Video sombreros", "$8.000 por día", "Empieza a gastar"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en: %q", want, out)
		}
	}
}

func TestProposeAdStatus_AlreadyPausedIsExplained(t *testing.T) {
	res, _ := proposeAdStatusHandler(app.NewProposeEntityStatus(entityReader(), memstore.New()))(
		context.Background(), newRequest(map[string]any{"ad_id": "301", "action": "pause"}))
	if !res.IsError || !strings.Contains(resultText(res), "ya está en ese estado") {
		t.Errorf("respuesta inesperada: %q", resultText(res))
	}
}

func TestConfirmAdPause_RemindsToRecordTheCycle(t *testing.T) {
	fake := entityReader()
	fake.ad.Status = domain.CampaignActive
	store := memstore.New()
	res, _ := proposeAdStatusHandler(app.NewProposeEntityStatus(fake, store))(
		context.Background(), newRequest(map[string]any{"ad_id": "301", "action": "pause"}))
	confirm := confirmActionHandler(app.NewConfirmProposal(store, fake, &noopWriter{}, passGate{}, nil))
	res2, _ := confirm(context.Background(), newRequest(map[string]any{"proposal_id": proposalIDFrom(t, resultText(res)), "recommendation_id": 1}))
	if got := resultText(res2); !strings.Contains(got, "set_ad_state") {
		t.Errorf("tiene que recordar registrar el ciclo: %q", got)
	}
}

func TestEntityStatusTools_AreNotDestructive(t *testing.T) {
	for _, tool := range [...]struct {
		name string
		got  string
		ro   *bool
	}{
		{"propose_adset_status", proposeAdSetStatusTool().Name, proposeAdSetStatusTool().Annotations.ReadOnlyHint},
		{"propose_ad_status", proposeAdStatusTool().Name, proposeAdStatusTool().Annotations.ReadOnlyHint},
	} {
		if tool.got != tool.name {
			t.Errorf("nombre = %q, want %q", tool.got, tool.name)
		}
		if tool.ro == nil || !*tool.ro {
			t.Errorf("%s no cambia nada: tiene que ser de sólo lectura", tool.name)
		}
	}
}
