package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestCopyChange_ValidateAndNormalize(t *testing.T) {
	tests := []struct {
		name    string
		in      CopyChange
		wantErr bool
	}{
		{name: "sólo texto", in: CopyChange{PrimaryText: "Sombreros nuevos"}},
		{name: "sólo título", in: CopyChange{Headline: "Más Hats"}},
		{name: "los dos", in: CopyChange{PrimaryText: "a\nb", Headline: "c"}},
		{name: "vacío", in: CopyChange{PrimaryText: "  ", Headline: ""}, wantErr: true},
		{name: "texto largo", in: CopyChange{PrimaryText: strings.Repeat("a", maxPrimaryText+1)}, wantErr: true},
		{name: "título largo", in: CopyChange{Headline: strings.Repeat("a", maxHeadline+1)}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.in.Normalize().Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil && !errors.Is(err, ErrInvalidCopyChange) {
				t.Errorf("err = %v, want ErrInvalidCopyChange", err)
			}
		})
	}
}

func TestCopyChange_NormalizeTrimsAndUnifiesLineBreaks(t *testing.T) {
	got := CopyChange{PrimaryText: "  hola\r\nchau \n", Headline: " Título "}.Normalize()

	if got.PrimaryText != "hola\nchau" || got.Headline != "Título" {
		t.Fatalf("got %+v", got)
	}
}

func TestCopyChange_MainValueRoundTrip(t *testing.T) {
	c := CopyChange{PrimaryText: "Elegí tu sombrero | envío gratis", Headline: "Más Hats"}

	mv := c.MainValue()
	back, err := ParseCopyChange(mv)

	if err != nil || back != c {
		t.Fatalf("mv = %s, back = %+v, err = %v", mv, back, err)
	}
	if mv != `{"primary_text":"Elegí tu sombrero | envío gratis","headline":"Más Hats"}` {
		t.Errorf("mv = %s", mv)
	}
	if only := (CopyChange{Headline: "x"}).MainValue(); only != `{"headline":"x"}` {
		t.Errorf("sin texto = %s", only)
	}
}

func TestParseCopyChange_CanonicalizesAndRejects(t *testing.T) {
	got, err := ParseCopyChange(`{"headline":" x ","primary_text":"a\r\nb"}`)
	if err != nil || got.MainValue() != `{"primary_text":"a\nb","headline":"x"}` {
		t.Fatalf("got %+v err %v", got, err)
	}
	for _, bad := range []string{"", "texto suelto", `{}`, `{"primary_text":""}`, `{"otro":"x"}`} {
		if _, err := ParseCopyChange(bad); !errors.Is(err, ErrInvalidCopyChange) {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}
