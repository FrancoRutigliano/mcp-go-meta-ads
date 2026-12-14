package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

func campaignPixelReader() *fakeReader {
	return &fakeReader{sources: domain.AudienceSources{PixelIDs: []string{"2168842219931692"}}}
}

func TestProposeNewCampaign_ProposeThenConfirm(t *testing.T) {
	fake, store, writer := campaignPixelReader(), memstore.New(), &noopWriter{}
	propose := proposeNewCampaignHandler(app.NewProposeNewCampaign(fake, store, "act_331498724"))

	res, _ := propose(context.Background(), newRequest(map[string]any{
		"name": "Ventas gorras", "daily_budget": 5000.0, "targeting": []any{"age:25-45", "gender:female"},
	}))
	out := resultText(res)
	if res.IsError || writer.calls != 0 {
		t.Fatalf("propose tiene que responder sin escribir: %q", out)
	}
	for _, want := range []string{"Ventas gorras", "$5.000", "pausad", "compras", "age:25-45", "gender:female",
		"target_type=account", "target_id=act_331498724", "type=new_campaign", "variable_changed=budget", "main_value=5000.00|Ventas gorras|age:25-45;gender:female", "confirm_action"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en: %q", want, out)
		}
	}

	confirm := confirmActionHandler(app.NewConfirmProposal(store, fake, writer, passGate{}, nil))
	res2, _ := confirm(context.Background(), newRequest(map[string]any{"proposal_id": proposalIDFrom(t, out), "recommendation_id": 1}))
	got := resultText(res2)
	if res2.IsError || writer.calls != 2 {
		t.Fatalf("confirm no creó campaña y conjunto: %q (llamadas %d)", got, writer.calls)
	}
	for _, want := range []string{"Hecho", "120000000000100", "120000000000200", "pausad", "propose_duplicate"} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q en: %q", want, got)
		}
	}
}

func TestProposeNewCampaign_ExplainsBadInput(t *testing.T) {
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"sin presupuesto", map[string]any{"name": "x"}, "presupuesto"},
		{"segmentación mal escrita", map[string]any{"name": "x", "daily_budget": 5000.0, "targeting": []any{"mujeres"}}, "segmentación"},
		{"parte repetida", map[string]any{"name": "x", "daily_budget": 5000.0, "targeting": []any{"age:20-30", "age:30-40"}}, "una vez"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, _ := proposeNewCampaignHandler(app.NewProposeNewCampaign(campaignPixelReader(), memstore.New(), "act_331498724"))(
				context.Background(), newRequest(tc.args))
			if !res.IsError || !strings.Contains(resultText(res), tc.want) {
				t.Errorf("respuesta = %q, quería que mencione %q", resultText(res), tc.want)
			}
		})
	}
}

func TestPresentError_CampaignPartialSaysWhatExists(t *testing.T) {
	err := domain.NewError(domain.KindUpstream, "app.ConfirmProposal",
		&domain.CampaignPartialError{CampaignID: "120000000000100", Cause: errors.New("x")})

	msg := confirmErrorMessage(err)

	for _, want := range []string{"120000000000100", "pausada", "no gasta"} {
		if !strings.Contains(msg, want) {
			t.Errorf("falta %q en: %q", want, msg)
		}
	}
	if strings.HasPrefix(msg, "No se ejecutó nada") {
		t.Errorf("la campaña sí se creó: %q", msg)
	}
}
