package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
)

type stubProducts struct{ stock int }

func (s stubProducts) Product(context.Context, int64) (store.Product, error) {
	stock := s.stock
	return store.Product{ID: 77, Name: "Capelina Riviera", Published: true, URL: "https://www.mashats.com.ar/productos/capelina",
		ImageURL: "https://cdn.tiendanube.com/capelina.jpg", Variants: []store.Variant{{ID: 1, Stock: &stock}}}, nil
}

type stubImages struct{}

func (stubImages) Fetch(context.Context, string, int64) ([]byte, error) { return []byte("JPEG"), nil }

func newAdReader() *fakeReader {
	return &fakeReader{adSet: domain.AdSet{ID: "201", Name: "Remarketing 30 días", Status: domain.CampaignPaused, CampaignID: "101"}}
}

func newAdArgs() map[string]any {
	return map[string]any{"adset_id": "201", "product_id": 77, "primary_text": "Sol sin drama", "headline": "Capelina Riviera"}
}

func TestProposeNewAd_ProposeThenConfirm(t *testing.T) {
	fake, props, writer := newAdReader(), memstore.New(), &noopWriter{}
	propose := proposeNewAdHandler(app.NewProposeNewAd(fake, props, stubProducts{stock: 3}, nil))

	res, _ := propose(context.Background(), newRequest(newAdArgs()))
	out := resultText(res)
	if res.IsError || writer.calls != 0 {
		t.Fatalf("propose tiene que responder sin escribir: %q", out)
	}
	for _, want := range []string{"PAUSADO", "Remarketing 30 días", "Capelina Riviera (77)", "foto del producto", "SHOP_NOW",
		"https://www.mashats.com.ar/productos/capelina", "target_type=adset", "target_id=201", "type=new_ad",
		"variable_changed=creative", `main_value={"adset_id":"201","product_id":77,"media":"tiendanube"`, "confirm_action"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en: %q", want, out)
		}
	}

	uc := app.NewConfirmProposal(props, fake, writer, passGate{}, nil).WithNewAds(app.NewAdSetup{
		PageID: "105233628432336", Products: stubProducts{stock: 3}, Images: stubImages{},
	})
	res2, _ := confirmActionHandler(uc)(context.Background(), newRequest(map[string]any{"proposal_id": proposalIDFrom(t, out), "recommendation_id": 1}))
	got := resultText(res2)
	if res2.IsError || writer.copied != "new-ad-in:201" {
		t.Fatalf("confirm no creó el anuncio: %q (%s)", got, writer.copied)
	}
	for _, want := range []string{"Hecho", "120000000000400", "PAUSADO"} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q en: %q", want, got)
		}
	}
}

func TestProposeNewAd_ExplainsRefusals(t *testing.T) {
	cases := []struct {
		name     string
		products stubProducts
		args     map[string]any
		want     string
	}{
		{"sin stock", stubProducts{stock: 0}, newAdArgs(), "stock"},
		{"sin título", stubProducts{stock: 3}, map[string]any{"adset_id": "201", "product_id": 77, "primary_text": "x"}, "título"},
		{"archivo sin bucket", stubProducts{stock: 3}, func() map[string]any { a := newAdArgs(); a["creative_key"] = "final/1/final.mp4"; return a }(), "bucket"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, _ := proposeNewAdHandler(app.NewProposeNewAd(newAdReader(), memstore.New(), tc.products, nil))(context.Background(), newRequest(tc.args))
			if !res.IsError || !strings.Contains(resultText(res), tc.want) {
				t.Errorf("respuesta = %q, quería que mencione %q", resultText(res), tc.want)
			}
		})
	}
}
