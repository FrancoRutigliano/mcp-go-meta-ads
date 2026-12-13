package domain

import (
	"errors"
	"testing"
)

func TestParseAudienceSpec_Canonical(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"visitors:30d", "visitors:30d"},
		{" ADD_TO_CART:7d ", "add_to_cart:7d"},
		{"checkout:14d", "checkout:14d"},
		{"purchasers:180d", "purchasers:180d"},
		{"ig_engaged:365d", "ig_engaged:365d"},
		{" IG_FOLLOWERS ", "ig_followers"},
		{"lookalike:6994846317263:ar:1%", "lookalike:6994846317263:AR:1%"},
		{"lookalike:6994846317263:UY:10%", "lookalike:6994846317263:UY:10%"},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			s, err := ParseAudienceSpec(tc.in)
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got := s.Canonical(); got != tc.want {
				t.Errorf("Canonical() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseAudienceSpec_Rejects(t *testing.T) {
	for _, in := range []string{
		"", "visitors", "visitors:0d", "visitors:181d", "visitors:30", "ig_engaged:366d",
		"followers:30d", "lookalike:abc:AR:1%", "lookalike:123:ARG:1%", "lookalike:123:AR:0%",
		"lookalike:123:AR:11%", "lookalike:123:AR", "visitors:30d:extra", "ig_followers:30d",
	} {
		t.Run(in, func(t *testing.T) {
			if _, err := ParseAudienceSpec(in); !errors.Is(err, ErrInvalidAudience) {
				t.Errorf("err = %v, want ErrInvalidAudience", err)
			}
		})
	}
}

func TestAudienceSpec_SourceAndEvent(t *testing.T) {
	cases := []struct {
		spec       AudienceSpec
		source     AudienceSource
		pixelEvent string
	}{
		{AudienceSpec{Kind: AudienceVisitors, Days: 30}, SourcePixel, "PageView"},
		{AudienceSpec{Kind: AudienceAddToCart, Days: 30}, SourcePixel, "AddToCart"},
		{AudienceSpec{Kind: AudienceCheckout, Days: 30}, SourcePixel, "InitiateCheckout"},
		{AudienceSpec{Kind: AudiencePurchasers, Days: 30}, SourcePixel, "Purchase"},
		{AudienceSpec{Kind: AudienceIGEngaged, Days: 30}, SourceInstagram, ""},
		{AudienceSpec{Kind: AudienceIGFollowers}, SourceInstagram, ""},
		{AudienceSpec{Kind: AudienceLookalike, OriginID: "1", Country: "AR", Percent: 1}, SourceAudience, ""},
	}
	for _, tc := range cases {
		if got := tc.spec.Source(); got != tc.source {
			t.Errorf("%s: Source() = %q, want %q", tc.spec.Kind, got, tc.source)
		}
		if got := tc.spec.Kind.PixelEvent(); got != tc.pixelEvent {
			t.Errorf("%s: PixelEvent() = %q, want %q", tc.spec.Kind, got, tc.pixelEvent)
		}
	}
}

func TestAudienceSpec_DefaultName(t *testing.T) {
	cases := []struct {
		spec   AudienceSpec
		origin string
		want   string
	}{
		{AudienceSpec{Kind: AudienceAddToCart, Days: 30}, "", "MCP · Agregaron al carrito · 30 días"},
		{AudienceSpec{Kind: AudienceIGEngaged, Days: 365}, "", "MCP · Interactuaron en Instagram · 365 días"},
		{AudienceSpec{Kind: AudienceIGFollowers}, "", "MCP · Seguidores de Instagram"},
		{AudienceSpec{Kind: AudienceLookalike, OriginID: "1", Country: "AR", Percent: 2}, "Compradores", "MCP · Similar 2% AR · Compradores"},
	}
	for _, tc := range cases {
		if got := tc.spec.DefaultName(tc.origin); got != tc.want {
			t.Errorf("DefaultName() = %q, want %q", got, tc.want)
		}
	}
}

func TestAudienceInfo_CanSeedLookalike(t *testing.T) {
	cases := []struct {
		name string
		a    AudienceInfo
		want bool
	}{
		{"web de la cuenta", AudienceInfo{Kind: AudienceListCustom, AccountID: "331498724"}, true},
		{"de otra cuenta", AudienceInfo{Kind: AudienceListCustom, AccountID: "999"}, false},
		{"un similar", AudienceInfo{Kind: AudienceListLookalike, AccountID: "331498724"}, false},
		{"guardado", AudienceInfo{Kind: AudienceListSaved, AccountID: "331498724"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.a.CanSeedLookalike("act_331498724"); got != tc.want {
				t.Errorf("CanSeedLookalike = %v, want %v", got, tc.want)
			}
		})
	}
}
