package registryapp

import (
	"context"
	"errors"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

type fakeAds struct {
	ad    domain.Ad
	err   error
	calls int
}

func (f *fakeAds) GetAd(context.Context, string) (domain.Ad, error) {
	f.calls++
	return f.ad, f.err
}

func TestSetAdStatePaused_ChecksMeta(t *testing.T) {
	cases := []struct {
		name    string
		ad      domain.Ad
		readErr error
		wantErr error
		wantKnd domain.Kind
	}{
		{"pausado en Meta", domain.Ad{ID: "ad1", Status: domain.CampaignPaused, EffectiveStatus: "PAUSED"}, nil, nil, ""},
		{"sólo su conjunto está pausado", domain.Ad{ID: "ad1", Status: domain.CampaignActive, EffectiveStatus: "ADSET_PAUSED"}, nil, ErrAdStillRunning, domain.KindInvalidInput},
		{"sigue activo en Meta", domain.Ad{ID: "ad1", Status: domain.CampaignActive, EffectiveStatus: "ACTIVE"}, nil, ErrAdStillRunning, domain.KindInvalidInput},
		{"Meta no responde", domain.Ad{}, domain.NewError(domain.KindUpstream, "meta.GetAd", errors.New("caída")), nil, domain.KindUpstream},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base, store := newService(t, &allowAll{})
			ads := &fakeAds{ad: tc.ad, err: tc.readErr}
			s := base.WithAdReader(ads)

			_, err := s.SetAdState(context.Background(), "ad1", registry.AdPaused, "CPA alto")
			if tc.wantKnd == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if domain.KindOf(err) != tc.wantKnd || (tc.wantErr != nil && !errors.Is(err, tc.wantErr)) {
				t.Fatalf("err = %v (kind %q)", err, domain.KindOf(err))
			}
			if _, found, _ := store.GetAdState(context.Background(), "ad1"); found {
				t.Error("no tiene que guardar el estado si Meta no lo confirma")
			}
		})
	}
}

func TestSetAdState_OtherStatesDoNotAskMeta(t *testing.T) {
	base, _ := newService(t, &allowAll{})
	ads := &fakeAds{}
	if _, err := base.WithAdReader(ads).SetAdState(context.Background(), "ad1", registry.AdLearning, "nuevo"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ads.calls != 0 {
		t.Error("sólo la pausa se verifica contra Meta")
	}
}

func TestWithAdReader_DoesNotChangeTheOriginal(t *testing.T) {
	base, _ := newService(t, &allowAll{})
	_ = base.WithAdReader(&fakeAds{})
	if base.ads != nil {
		t.Error("WithAdReader tiene que devolver una copia")
	}
}
