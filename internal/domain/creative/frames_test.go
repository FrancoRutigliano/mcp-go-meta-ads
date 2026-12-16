package creative

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func secs(s ...float64) []time.Duration {
	out := make([]time.Duration, 0, len(s))
	for _, v := range s {
		out = append(out, time.Duration(v*float64(time.Second)))
	}
	return out
}

func TestFramePlan_SpreadsFramesOverTheVideo(t *testing.T) {
	cases := map[string]struct {
		duration, every time.Duration
		wantEvery       time.Duration
		wantTimes       []time.Duration
	}{
		"8 s en automático: 6 cuadros":       {8 * time.Second, 0, 8 * time.Second / 6, nil},
		"3 s en automático: uno por segundo": {3 * time.Second, 0, time.Second, secs(0.5, 1.5, 2.5)},
		"pedido cada 2 s":                    {8 * time.Second, 2 * time.Second, 2 * time.Second, secs(1, 3, 5, 7)},
		"pedido muy seguido se reparte en 8": {16 * time.Second, 500 * time.Millisecond, 2 * time.Second, secs(1, 3, 5, 7, 9, 11, 13, 15)},
		"sin largo: el primer cuadro":        {0, 0, 0, secs(0)},
		"8,9 s cada 1 s llega al final":      {8900 * time.Millisecond, time.Second, 1112500 * time.Microsecond, nil},
	}
	for name, c := range cases {
		every, times := FramePlan(c.duration, c.every)
		if every != c.wantEvery {
			t.Errorf("%s: cada %s, quería %s", name, every, c.wantEvery)
		}
		if c.wantTimes != nil && !reflect.DeepEqual(times, c.wantTimes) {
			t.Errorf("%s: momentos %v, quería %v", name, times, c.wantTimes)
		}
		if len(times) == 0 || len(times) > MaxFrames {
			t.Errorf("%s: %d cuadros", name, len(times))
		}
		if c.duration > 0 && times[len(times)-1] < c.duration-every {
			t.Errorf("%s: el último cuadro (%s) deja afuera el final", name, times[len(times)-1])
		}
		for _, at := range times {
			if c.duration > 0 && at >= c.duration {
				t.Errorf("%s: %s pasa el largo", name, at)
			}
		}
	}
}

func TestFrameRequestValidate(t *testing.T) {
	ok := []FrameRequest{
		{Key: "uploads/20261216-121650-cd66.mp4"},
		{Key: "uploads/clip.MOV", Every: time.Second},
		{Key: "final/7/final.mp4", Every: 60 * time.Second},
	}
	for _, r := range ok {
		if err := r.Validate(); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
	bad := map[string]FrameRequest{
		"sin clave":        {},
		"carpeta rara":     {Key: "otra/clip.mp4"},
		"foto":             {Key: "uploads/foto.jpg"},
		"música":           {Key: "music/tema.mp3"},
		"intervalo chico":  {Key: "uploads/a.mp4", Every: 100 * time.Millisecond},
		"intervalo grande": {Key: "uploads/a.mp4", Every: 2 * time.Minute},
	}
	for name, r := range bad {
		if err := r.Validate(); !errors.Is(err, ErrInvalidFrames) && !errors.Is(err, ErrInvalidKey) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestMediaInfoDisplaySize_TurnsPortraitPhoneVideos(t *testing.T) {
	if w, h := (MediaInfo{Width: 1920, Height: 1080, Rotation: -90}).DisplaySize(); w != 1080 || h != 1920 {
		t.Errorf("girado = %dx%d", w, h)
	}
	if w, h := (MediaInfo{Width: 1080, Height: 1920}).DisplaySize(); w != 1080 || h != 1920 {
		t.Errorf("derecho = %dx%d", w, h)
	}
}
