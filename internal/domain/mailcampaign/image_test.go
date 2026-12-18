package mailcampaign

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const testImage = "uploads/20261218-101500-abc.jpg"

func imageDraft() Draft {
	d := draft()
	d.Variable = VarNone
	d.Versions = []Version{{Subject: "Llegó el verano", ImageKey: testImage, ImageAlt: "Capelinas de verano", SendHour: 10}}
	return d
}

func TestNewAcceptsAnImageWithoutTextOrProducts(t *testing.T) {
	c, err := New(imageDraft(), rules(), now)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if v := c.Versions[0]; v.ImageKey != testImage || v.ImageAlt != "Capelinas de verano" || v.Body != "" {
		t.Fatalf("versión mal armada: %+v", v)
	}
}

func TestNewRejectsBadImages(t *testing.T) {
	cases := map[string]func(v *Version){
		"sin texto ni imagen":       func(v *Version) { v.ImageKey, v.ImageAlt = "", "" },
		"imagen sin descripción":    func(v *Version) { v.ImageAlt = " " },
		"descripción sin imagen":    func(v *Version) { v.ImageKey = ""; v.Body = "Hola" },
		"fuera de uploads":          func(v *Version) { v.ImageKey = "final/3/final.mp4" },
		"ruta con ..":               func(v *Version) { v.ImageKey = "uploads/../final/x.jpg" },
		"video":                     func(v *Version) { v.ImageKey = "uploads/20261216-video.mp4" },
		"webp":                      func(v *Version) { v.ImageKey = "uploads/foto.webp" },
		"descripción larga":         func(v *Version) { v.ImageAlt = strings.Repeat("a", maxImageAltRunes+1) },
		"descripción de 2 líneas":   func(v *Version) { v.ImageAlt = "a\nb" },
		"descripción con reemplazo": func(v *Version) { v.ImageAlt = "Hola {nombre}" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			d := imageDraft()
			v := d.Versions[0]
			mutate(&v)
			d.Versions = []Version{v}
			if _, err := New(d, rules(), now); !errors.Is(err, ErrInvalid) {
				t.Fatalf("esperaba ErrInvalid, vino %v", err)
			}
		})
	}
}

func TestNewAcceptsImageExtensionsInAnyCase(t *testing.T) {
	for _, key := range []string{"uploads/a.JPG", "uploads/a.jpeg", "uploads/a.png", "uploads/a.gif"} {
		d := imageDraft()
		d.Versions[0].ImageKey = key
		if _, err := New(d, rules(), now); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
	}
}

func TestDifferencesCountsTheImageAsContent(t *testing.T) {
	a := Version{Subject: "s", ImageKey: testImage, ImageAlt: "x", SendHour: 10}
	for name, b := range map[string]Version{
		"otra imagen":      {Subject: "s", ImageKey: "uploads/otra.jpg", ImageAlt: "x", SendHour: 10},
		"otra descripción": {Subject: "s", ImageKey: testImage, ImageAlt: "y", SendHour: 10},
	} {
		if got := Differences(a, b); !slices.Equal(got, []Variable{VarContent}) {
			t.Fatalf("%s: diferencias %v", name, got)
		}
	}
}

func TestImageTokenIsShortAndStable(t *testing.T) {
	tok := ImageToken(testImage)
	if len(tok) != imageTokenLen || tok != ImageToken(testImage) || tok == ImageToken("uploads/otra.jpg") {
		t.Fatalf("token %q", tok)
	}
}

func TestCheckImageObject(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		size        int64
		wantErr     bool
	}{
		{"jpg", "image/jpeg", 800 << 10, false},
		{"png con parámetro", "image/png; charset=binary", 1 << 20, false},
		{"muy pesada", "image/jpeg", MaxImageBytes + 1, true},
		{"vacía", "image/jpeg", 0, true},
		{"no es imagen", "video/mp4", 1 << 20, true},
		{"webp", "image/webp", 1 << 20, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckImageObject(testImage, tc.contentType, tc.size)
			if (err != nil) != tc.wantErr || (err != nil && !errors.Is(err, ErrInvalid)) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
