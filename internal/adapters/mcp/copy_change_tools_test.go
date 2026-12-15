package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

func copyReader(editable bool) *fakeReader {
	return &fakeReader{adCopy: domain.AdCopy{
		Ad:         domain.Ad{ID: "301", Name: "Reel GRWM", Status: domain.CampaignPaused, AdSetID: "201", CampaignID: "101"},
		CreativeID: "555", PrimaryTexts: []string{"uno", "dos"}, Headlines: []string{"Más Hats", "Sumá sombreros"}, TextEditable: editable,
	}}
}

func oneHeadline() *fakeReader {
	r := copyReader(true)
	r.adCopy.Headlines = []string{"Más Hats"}
	return r
}

func TestProposeCopyChange_ProposeThenConfirm(t *testing.T) {
	fake, store, writer := copyReader(true), memstore.New(), &noopWriter{}
	propose := proposeCopyChangeHandler(app.NewProposeCopyChange(fake, store))

	res, _ := propose(context.Background(), newRequest(map[string]any{"ad_id": "301", "primary_text": "Elegí tu sombrero"}))
	out := resultText(res)
	if res.IsError || writer.calls != 0 {
		t.Fatalf("propose tiene que responder sin escribir: %q", out)
	}
	for _, want := range []string{"Reel GRWM", "uno", "dos", "Elegí tu sombrero", "2 variantes", "El título no cambia",
		"target_type=ad", "target_id=301", "type=copy_change", "variable_changed=copy",
		`main_value={"primary_text":"Elegí tu sombrero"}`, "confirm_action"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en: %q", want, out)
		}
	}

	confirm := confirmActionHandler(app.NewConfirmProposal(store, fake, writer, passGate{}, nil))
	res2, _ := confirm(context.Background(), newRequest(map[string]any{"proposal_id": proposalIDFrom(t, out), "recommendation_id": 1}))
	got := resultText(res2)
	if res2.IsError || writer.calls != 1 {
		t.Fatalf("confirm no cambió el texto: %q (llamadas %d)", got, writer.calls)
	}
	for _, want := range []string{"Hecho", "Reel GRWM", "revis"} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q en: %q", want, got)
		}
	}
}

func TestProposeCopyChange_ExplainsRefusals(t *testing.T) {
	cases := []struct {
		name   string
		reader *fakeReader
		args   map[string]any
		want   string
	}{
		{"sin texto", copyReader(true), map[string]any{"ad_id": "301"}, "texto"},
		{"publicación", copyReader(false), map[string]any{"ad_id": "301", "primary_text": "x"}, "publicación"},
		{"igual", oneHeadline(), map[string]any{"ad_id": "301", "headline": "Más Hats"}, "ya tiene ese texto"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, _ := proposeCopyChangeHandler(app.NewProposeCopyChange(tc.reader, memstore.New()))(context.Background(), newRequest(tc.args))
			if !res.IsError || !strings.Contains(resultText(res), tc.want) {
				t.Errorf("respuesta = %q, quería que mencione %q", resultText(res), tc.want)
			}
		})
	}
}
