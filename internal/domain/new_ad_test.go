package domain

import (
	"errors"
	"strings"
	"testing"
)

func validNewAd() NewAdRequest {
	return NewAdRequest{AdSetID: "120200000000001", ProductID: 77, PrimaryText: " Sol sin drama \r\n", Headline: "Capelina Riviera",
		Link: "https://www.mashats.com.ar/productos/capelina"}
}

func TestNewAdRequest_NormalizeFillsDefaults(t *testing.T) {
	r := validNewAd().Normalize()
	if r.CTA != DefaultCTA || r.Media != MediaFromStore || r.PrimaryText != "Sol sin drama" {
		t.Fatalf("Normalize = %+v", r)
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestNewAdRequest_ValidateRejectsBadFields(t *testing.T) {
	cases := map[string]func(*NewAdRequest){
		"conjunto":   func(r *NewAdRequest) { r.AdSetID = "abc" },
		"producto":   func(r *NewAdRequest) { r.ProductID = 0 },
		"texto":      func(r *NewAdRequest) { r.PrimaryText = "" },
		"título":     func(r *NewAdRequest) { r.Headline = strings.Repeat("a", 256) },
		"botón":      func(r *NewAdRequest) { r.CTA = "CALL_NOW" },
		"link http":  func(r *NewAdRequest) { r.Link = "http://x.com" },
		"extensión":  func(r *NewAdRequest) { r.Media = "final/1/final.gif" },
		"link vacío": nil,
	}
	for name, mutate := range cases {
		r := validNewAd().Normalize()
		if mutate == nil {
			r.Link = ""
			if err := r.Validate(); err != nil {
				t.Errorf("%s: el link vacío se completa después, err = %v", name, err)
			}
			continue
		}
		mutate(&r)
		if err := r.Validate(); !errors.Is(err, ErrInvalidNewAd) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestNewAdRequest_MainValueRoundTrips(t *testing.T) {
	r := validNewAd().Normalize()
	r.Media = "final/13/final.mp4"
	v := r.MainValue()
	if !strings.HasPrefix(v, `{"adset_id":"120200000000001","product_id":77,"media":"final/13/final.mp4"`) || strings.Contains(v, `&`) {
		t.Fatalf("MainValue = %s", v)
	}
	back, err := ParseNewAdRequest(v)
	if err != nil || back != r {
		t.Fatalf("ida y vuelta = %+v, %v", back, err)
	}
	r.Link = ""
	if _, err := ParseNewAdRequest(r.MainValue()); !errors.Is(err, ErrInvalidNewAd) {
		t.Fatalf("sin link: %v", err)
	}
	if _, err := ParseNewAdRequest(`{"adset_id":"1","extra":1}`); !errors.Is(err, ErrInvalidNewAd) {
		t.Fatalf("campo desconocido: %v", err)
	}
}

func TestMediaKindOf(t *testing.T) {
	for key, want := range map[string]MediaKind{"final/1/final.mp4": MediaVideo, "x/a.MOV": MediaVideo, "a.jpg": MediaImage, "a.PNG": MediaImage} {
		if got, err := MediaKindOf(key); err != nil || got != want {
			t.Errorf("MediaKindOf(%q) = %q, %v", key, got, err)
		}
	}
}
