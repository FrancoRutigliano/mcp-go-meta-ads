package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

func duplicateReader() *fakeReader {
	return &fakeReader{
		ad:       domain.Ad{ID: "6994844031001", Name: "Video fedora", Status: domain.CampaignActive, AdSetID: "6994844031663", CampaignID: "6994844030000"},
		adSet:    domain.AdSet{ID: "6960821350463", Name: "3.1 Todos", Status: domain.CampaignPaused, CampaignID: "6994844030000"},
		campaign: domain.Campaign{ID: "6994844030000", Name: "Ventas 2026", Status: domain.CampaignActive},
		adSetAds: []domain.Ad{
			{ID: "6994844031001", Status: domain.CampaignActive, AdSetID: "6960821350463", CampaignID: "6994844030000"},
			{ID: "6994844031002", Status: domain.CampaignPaused, AdSetID: "6960821350463", CampaignID: "6994844030000"},
		},
	}
}

func TestProposeDuplicate_AdThenConfirm(t *testing.T) {
	fake, store, writer := duplicateReader(), memstore.New(), &noopWriter{}
	propose := proposeDuplicateHandler(app.NewProposeDuplicate(fake, store))

	res, _ := propose(context.Background(), newRequest(map[string]any{"level": "ad", "source_id": "6994844031001", "destination_id": "6960821350463"}))
	out := resultText(res)
	if res.IsError || writer.calls != 0 {
		t.Fatalf("propose tiene que responder sin escribir: %q", out)
	}
	for _, want := range []string{"Video fedora", "3.1 Todos", "pausada", "target_type=ad", "target_id=6994844031001",
		"type=duplicate", "variable_changed=audience", "main_value=6960821350463", "confirm_action"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en: %q", want, out)
		}
	}

	confirm := confirmActionHandler(app.NewConfirmProposal(store, fake, writer, passGate{}, nil))
	res2, _ := confirm(context.Background(), newRequest(map[string]any{"proposal_id": proposalIDFrom(t, out), "recommendation_id": 1}))
	got := resultText(res2)
	if res2.IsError || writer.copied != "ad:6994844031001->6960821350463" {
		t.Fatalf("confirm no copió: %q", got)
	}
	for _, want := range []string{"Hecho", "120000000000010", "pausada"} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q en: %q", want, got)
		}
	}
}

func TestProposeDuplicate_AdSetDeclaresBudget(t *testing.T) {
	res, _ := proposeDuplicateHandler(app.NewProposeDuplicate(duplicateReader(), memstore.New()))(context.Background(),
		newRequest(map[string]any{"level": "adset", "source_id": "6960821350463"}))
	out := resultText(res)
	for _, want := range []string{"3.1 Todos", "Ventas 2026", "con sus 2 anuncios", "target_type=adset", "variable_changed=budget", "main_value=6994844030000"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en: %q", want, out)
		}
	}
}

func TestProposeDuplicate_ExplainsSameAdSet(t *testing.T) {
	res, _ := proposeDuplicateHandler(app.NewProposeDuplicate(duplicateReader(), memstore.New()))(context.Background(),
		newRequest(map[string]any{"level": "ad", "source_id": "6994844031001", "destination_id": "6994844031663"}))
	if !res.IsError || !strings.Contains(resultText(res), "mismo conjunto") {
		t.Errorf("respuesta = %q", resultText(res))
	}
}

func TestPresentError_CopyUncertainTellsToCheckMeta(t *testing.T) {
	err := domain.NewError(domain.KindUpstream, "app.ConfirmProposal", fmt.Errorf("%w: %w", domain.ErrCopyUncertain, errors.New("timeout")))

	msg, ok := proposalMessage(err)

	if !ok || !strings.Contains(msg, "copia MCP") || !strings.Contains(msg, "pedirla de nuevo") {
		t.Errorf("mensaje = %q", msg)
	}
}

func TestPresentError_PartialCopySaysWhatIsMissing(t *testing.T) {
	partial := &domain.CopyPartialError{AdSetID: "120000000000020", Copied: []string{"401"}, Missing: []string{"402", "403"},
		Cause: domain.NewError(domain.KindInvalidInput, "meta.CopyAd", domain.ErrInstagramPostNotCopyable)}
	err := domain.NewError(domain.KindUpstream, "app.ConfirmProposal", partial)

	msg, ok := proposalMessage(err)

	for _, want := range []string{"120000000000020", "1 de 3", "402, 403", "pausad", "Instagram"} {
		if !ok || !strings.Contains(msg, want) {
			t.Errorf("falta %q en: %q", want, msg)
		}
	}
}

func TestPresentError_InstagramPostNotCopyable(t *testing.T) {
	msg, ok := proposalMessage(domain.NewError(domain.KindInvalidInput, "meta.CopyAd", domain.ErrInstagramPostNotCopyable))

	if !ok || !strings.Contains(msg, "Instagram") || !strings.Contains(msg, "sigue publicado") {
		t.Errorf("mensaje = %q", msg)
	}
}

func TestPresentError_PartialCopyUncertainAdAsksToCheck(t *testing.T) {
	partial := &domain.CopyPartialError{AdSetID: "120000000000020", Missing: []string{"401", "402"}, Uncertain: true,
		Cause: domain.NewError(domain.KindUpstream, "meta.CopyAd", errors.New("timeout"))}

	msg, _ := proposalMessage(domain.NewError(domain.KindUpstream, "app.ConfirmProposal", partial))

	for _, want := range []string{"401", "copia MCP", "no sé si"} {
		if !strings.Contains(msg, want) {
			t.Errorf("falta %q en: %q", want, msg)
		}
	}
}

func TestPresentError_PartialCopyRateLimited(t *testing.T) {
	partial := &domain.CopyPartialError{AdSetID: "120000000000020", Copied: []string{"401"}, Missing: []string{"402"},
		Cause: domain.NewError(domain.KindRateLimited, "meta.CopyAd", errors.New("code=17"))}

	msg, _ := proposalMessage(domain.NewError(domain.KindUpstream, "app.ConfirmProposal", partial))

	if !strings.Contains(msg, "frenó") || strings.Contains(msg, "rechazó") {
		t.Errorf("mensaje = %q", msg)
	}
}

func TestPresentError_DriftMentionsAds(t *testing.T) {
	msg, _ := proposalMessage(domain.NewError(domain.KindInvalidInput, "app.ConfirmProposal", domain.ErrDuplicateDrifted))

	if !strings.Contains(msg, "anuncios") {
		t.Errorf("mensaje = %q", msg)
	}
}

// Una copia parcial escribió en Meta: nunca puede decir "No se ejecutó nada",
// aunque el motivo del anuncio que falló sea un rechazo explícito de Meta.
func TestConfirmErrorMessage_PartialCopyNeverSaysNothingRan(t *testing.T) {
	cause := domain.NewError(domain.KindInvalidInput, "meta.CopyAd", &domain.MetaRejection{Message: "rechazado"})
	partial := &domain.CopyPartialError{AdSetID: "52575071995267", Missing: []string{"401"}, Cause: cause}

	msg := confirmErrorMessage(domain.NewError(domain.KindUpstream, "app.ConfirmProposal", partial))

	if strings.Contains(msg, "No se ejecutó nada") || !strings.Contains(msg, "52575071995267") {
		t.Errorf("mensaje = %q", msg)
	}
}

// Sólo un rechazo explícito (4xx) asegura que no se escribió nada.
func TestConfirmErrorMessage_AmbiguousMetaErrorDoesNotClaimNothingRan(t *testing.T) {
	err := domain.NewError(domain.KindUpstream, "meta.UpdateAdSetBudget", &domain.MetaRejection{Message: "error interno"})

	if msg := confirmErrorMessage(err); strings.Contains(msg, "No se ejecutó nada") {
		t.Errorf("mensaje = %q", msg)
	}
}

func TestPresentError_AppInDevelopmentMode(t *testing.T) {
	msg, ok := proposalMessage(domain.NewError(domain.KindInvalidInput, "meta.CopyAd", domain.ErrAppInDevelopmentMode))

	if !ok || !strings.Contains(msg, "modo desarrollo") || !strings.Contains(msg, "Live") {
		t.Errorf("mensaje = %q", msg)
	}
}
