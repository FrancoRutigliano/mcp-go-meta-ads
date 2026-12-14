package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

type fakePixelReader struct {
	pixels    []string
	hours     []domain.PixelHourCount
	truncated bool
	err       error
	gotPixel  string
	gotSince  time.Time
	gotUntil  time.Time
}

func (f *fakePixelReader) GetAudienceSources(context.Context) (domain.AudienceSources, error) {
	return domain.AudienceSources{PixelIDs: f.pixels}, nil
}

func (f *fakePixelReader) GetPixelHourly(_ context.Context, pixelID string, since, until time.Time) ([]domain.PixelHourCount, bool, error) {
	f.gotPixel, f.gotSince, f.gotUntil = pixelID, since, until
	return f.hours, f.truncated, f.err
}

var pixelNow = time.Date(2026, 12, 14, 15, 30, 0, 0, time.UTC)

func hourAgo(h int, event string, n int) domain.PixelHourCount {
	return domain.PixelHourCount{Start: pixelNow.Add(-time.Duration(h) * time.Hour), Event: event, Count: n}
}

func TestGetPixelStats_SumsEachWindow(t *testing.T) {
	r := &fakePixelReader{pixels: []string{"px1"}, hours: []domain.PixelHourCount{
		hourAgo(1, "PageView", 10), hourAgo(1, "AddToCart", 2), hourAgo(1, "ViewContent", 50),
		hourAgo(30, "PageView", 5), hourAgo(30, "Purchase", 1),
		hourAgo(100, "PageView", 7), hourAgo(100, "AddToCart", 3), hourAgo(100, "Purchase", 2),
	}}
	uc := NewGetPixelStatsWithClock(r, func() time.Time { return pixelNow })

	got, err := uc.Execute(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if got.PixelID != "px1" || r.gotPixel != "px1" {
		t.Fatalf("pixel = %q / pedido %q", got.PixelID, r.gotPixel)
	}
	if !r.gotSince.Equal(pixelNow.Add(-7*24*time.Hour)) || !r.gotUntil.Equal(pixelNow) {
		t.Errorf("rango pedido = %v..%v", r.gotSince, r.gotUntil)
	}
	want := []PixelWindow{
		{Label: "24 horas", Hours: 24, Counts: PixelCounts{PageView: 10, AddToCart: 2}},
		{Label: "3 días", Hours: 72, Counts: PixelCounts{PageView: 15, AddToCart: 2, Purchase: 1}},
		{Label: "7 días", Hours: 168, Counts: PixelCounts{PageView: 22, AddToCart: 5, Purchase: 3}},
	}
	if len(got.Windows) != len(want) {
		t.Fatalf("ventanas = %d", len(got.Windows))
	}
	for i := range want {
		if got.Windows[i] != want[i] {
			t.Errorf("ventana %d = %+v, quiero %+v", i, got.Windows[i], want[i])
		}
	}
}

func TestGetPixelStats_PixelChoice(t *testing.T) {
	cases := []struct {
		name     string
		pixels   []string
		asked    string
		wantKind domain.Kind
		wantID   string
	}{
		{"usa el único píxel", []string{"px1"}, "", "", "px1"},
		{"respeta el pedido", []string{"px1", "px2"}, "px2", "", "px2"},
		{"sin píxel", nil, "", domain.KindNotFound, ""},
		{"varios sin elegir", []string{"px1", "px2"}, "", domain.KindInvalidInput, ""},
		{"píxel ajeno", []string{"px1"}, "otro", domain.KindNotFound, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			uc := NewGetPixelStatsWithClock(&fakePixelReader{pixels: c.pixels}, func() time.Time { return pixelNow })
			got, err := uc.Execute(context.Background(), c.asked)
			if c.wantKind != "" {
				if domain.KindOf(err) != c.wantKind {
					t.Fatalf("err = %v, quiero kind %s", err, c.wantKind)
				}
				return
			}
			if err != nil || got.PixelID != c.wantID {
				t.Fatalf("got %q, err %v", got.PixelID, err)
			}
		})
	}
}

func TestGetPixelStats_PassesTruncationAndErrors(t *testing.T) {
	r := &fakePixelReader{pixels: []string{"px1"}, truncated: true}
	got, err := NewGetPixelStatsWithClock(r, func() time.Time { return pixelNow }).Execute(context.Background(), "")
	if err != nil || !got.Truncated {
		t.Fatalf("truncated = %v, err %v", got.Truncated, err)
	}

	boom := domain.NewError(domain.KindUpstream, "meta", errors.New("boom"))
	r = &fakePixelReader{pixels: []string{"px1"}, err: boom}
	if _, err := NewGetPixelStatsWithClock(r, func() time.Time { return pixelNow }).Execute(context.Background(), ""); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}
