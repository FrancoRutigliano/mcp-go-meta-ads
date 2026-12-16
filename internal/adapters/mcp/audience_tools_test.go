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

func audienceReader() *fakeReader {
	return &fakeReader{
		sources: domain.AudienceSources{PixelIDs: []string{"2168842219931692"}, InstagramIDs: []string{"17841405909592685"}},
		audience: domain.AudienceInfo{ID: "52524540392467", Name: "COMPRADORES 730", Kind: domain.AudienceListCustom,
			AccountID: "331498724", Ready: true},
		audiences: []domain.AudienceInfo{
			{ID: "52524540392467", Name: "COMPRADORES 730", Kind: domain.AudienceListCustom, Subtype: "WEBSITE",
				SizeLow: 1000, SizeHigh: 1200, Ready: true, Status: "Está desactualizada."},
			{ID: "6954459379663", Name: "COMPRADORES 180", Kind: domain.AudienceListCustom, SizeLow: 20, SizeHigh: 20, Ready: true},
			{ID: "6998622956863", Name: "Similar 3%", Kind: domain.AudienceListLookalike, SizeLow: -1, SizeHigh: -1, Ready: true},
			{ID: "6116927467263", Name: "Promo sombrero", Kind: domain.AudienceListSaved, SizeLow: 10600000, SizeHigh: 12500000, Ready: true},
		},
	}
}

func TestGetAudiences_ListsWithSizes(t *testing.T) {
	res, _ := getAudiencesHandler(app.NewGetAudiences(audienceReader()))(context.Background(), newRequest(nil))
	var got struct {
		Count     int           `json:"count"`
		Audiences []audienceDTO `json:"audiences"`
	}
	dataOf(t, res, &got)
	if got.Count != 4 || len(got.Audiences) != 4 {
		t.Fatalf("se esperaban 4 públicos: %+v", got)
	}
	byID := map[string]audienceDTO{}
	for _, a := range got.Audiences {
		byID[a.ID] = a
	}
	if a := byID["52524540392467"]; a.Size["low"] != 1000 || a.Size["high"] != 1200 || a.Status != "Está desactualizada." || a.Kind != string(domain.AudienceListCustom) {
		t.Errorf("COMPRADORES 730 inesperado: %+v", a)
	}
	if a := byID["6954459379663"]; !a.Under1000 || a.Size != nil {
		t.Errorf("COMPRADORES 180 debería figurar como menos de 1.000: %+v", a)
	}
	if a := byID["6998622956863"]; a.Size != nil || a.Under1000 || a.Kind != string(domain.AudienceListLookalike) {
		t.Errorf("Similar 3%% no tiene tamaño informado: %+v", a)
	}
	if a := byID["6116927467263"]; a.Size["low"] != 10600000 || a.Size["high"] != 12500000 {
		t.Errorf("Promo sombrero inesperado: %+v", a)
	}
}

func TestProposeAudience_ThenConfirm(t *testing.T) {
	fake, store, writer := audienceReader(), memstore.New(), &noopWriter{}
	propose := proposeAudienceHandler(app.NewProposeAudience(fake, store, "act_331498724"))

	res, _ := propose(context.Background(), newRequest(map[string]any{"kind": "add_to_cart", "days": 30}))
	out := resultText(res)
	if res.IsError || writer.calls != 0 {
		t.Fatalf("propose tiene que responder sin escribir: %q", out)
	}
	for _, want := range []string{"MCP · Agregaron al carrito · 30 días", "últimos 30 días", "No gasta",
		"target_type=account", "target_id=act_331498724", "type=new_audience", "main_value=add_to_cart:30d", "confirm_action"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en: %q", want, out)
		}
	}

	confirm := confirmActionHandler(app.NewConfirmProposal(store, fake, writer, passGate{}, nil))
	res2, _ := confirm(context.Background(), newRequest(map[string]any{"proposal_id": proposalIDFrom(t, out), "recommendation_id": 1}))
	got := resultText(res2)
	if res2.IsError || writer.calls != 1 || writer.audience.Spec.Kind != domain.AudienceAddToCart {
		t.Fatalf("confirm no creó: %q %+v", got, writer)
	}
	if !strings.Contains(got, "Se creó el público \"MCP · Agregaron al carrito · 30 días\" (id 120000000000001)") {
		t.Errorf("confirmación inesperada: %q", got)
	}
}

func TestProposeAudience_Lookalike(t *testing.T) {
	propose := proposeAudienceHandler(app.NewProposeAudience(audienceReader(), memstore.New(), "act_331498724"))
	res, _ := propose(context.Background(), newRequest(map[string]any{
		"kind": "lookalike", "origin_audience_id": "52524540392467", "percent": 2}))
	out := resultText(res)
	for _, want := range []string{"MCP · Similar 2% AR · COMPRADORES 730", "2 % más parecido", "main_value=lookalike:52524540392467:AR:2%"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en: %q", want, out)
		}
	}
}

func TestProposeAudience_ExplainsRejections(t *testing.T) {
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"días de más", map[string]any{"kind": "visitors", "days": 400}, "1 a 180 días"},
		{"tipo desconocido", map[string]any{"kind": "followers", "days": 30}, "no es válido"},
		{"días con decimales", map[string]any{"kind": "visitors", "days": 30.5}, "no es válido"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, _ := proposeAudienceHandler(app.NewProposeAudience(audienceReader(), memstore.New(), "act_331498724"))(
				context.Background(), newRequest(tc.args))
			if !res.IsError || !strings.Contains(resultText(res), tc.want) {
				t.Errorf("respuesta = %q", resultText(res))
			}
		})
	}
}

func TestConfirmMessage_ShowsMetasReason(t *testing.T) {
	err := domain.NewError(domain.KindInvalidInput, "meta.CreateCustomAudience",
		&domain.MetaRejection{Message: "El público de origen debe tener al menos 100 personas."})
	if got := confirmErrorMessage(err); !strings.Contains(got, "El público de origen debe tener al menos 100 personas.") {
		t.Errorf("mensaje = %q", got)
	}
	if got := confirmErrorMessage(errors.New("otro")); strings.Contains(got, "Meta lo rechazó") {
		t.Errorf("sin motivo de Meta no hay que inventarlo: %q", got)
	}
}

func TestAudienceTools_Annotations(t *testing.T) {
	for _, tool := range []struct {
		name     string
		readOnly bool
	}{{getAudiencesTool().Name, true}, {proposeAudienceTool().Name, true}} {
		if tool.name != "get_audiences" && tool.name != "propose_audience" {
			t.Errorf("nombre inesperado %q", tool.name)
		}
	}
	if !*proposeAudienceTool().Annotations.ReadOnlyHint || !*getAudiencesTool().Annotations.ReadOnlyHint {
		t.Error("las dos son sin efecto")
	}
}

func TestProposeAudience_Followers(t *testing.T) {
	res, _ := proposeAudienceHandler(app.NewProposeAudience(audienceReader(), memstore.New(), "act_331498724"))(
		context.Background(), newRequest(map[string]any{"kind": "ig_followers"}))
	out := resultText(res)
	for _, want := range []string{"MCP · Seguidores de Instagram", "siguen la cuenta de Instagram", "main_value=ig_followers"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en: %q", want, out)
		}
	}
}
