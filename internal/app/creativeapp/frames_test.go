package creativeapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

// frameMedia lee la info como fakeMedia y escribe cada cuadro con su momento.
type frameMedia struct {
	fakeMedia
	times []time.Duration
	width int
	fail  error
}

func (f *frameMedia) Frames(_ context.Context, _ string, times []time.Duration, dir string, width int) ([]string, error) {
	f.times, f.width = times, width
	if f.fail != nil {
		return nil, f.fail
	}
	var paths []string
	for i, at := range times {
		p := filepath.Join(dir, fmt.Sprintf("f%d.jpg", i))
		if err := os.WriteFile(p, []byte("jpeg@"+at.String()), 0o600); err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	return paths, nil
}

func newFrameReader(files map[string][]byte) (*FrameReader, *frameMedia) {
	media := &frameMedia{}
	return NewFrameReader(FrameDeps{Objects: newMemBucket(files), Media: media}), media
}

func TestFrames_ReturnsInfoAndJPEGsAtThePlannedTimes(t *testing.T) {
	r, media := newFrameReader(map[string][]byte{"uploads/clip.MP4": []byte("video:8s")})

	got, err := r.Frames(context.Background(), creative.FrameRequest{Key: " uploads/clip.MP4 ", Every: 2 * time.Second})

	if err != nil {
		t.Fatal(err)
	}
	if got.Key != "uploads/clip.MP4" || got.Info.Duration != 8*time.Second || got.Every != 2*time.Second || got.Size != 8 {
		t.Fatalf("resultado = %+v", got)
	}
	if len(got.Frames) != 4 || got.Frames[1].At != 3*time.Second || string(got.Frames[1].JPEG) != "jpeg@3s" {
		t.Fatalf("cuadros = %+v", got.Frames)
	}
	if media.width != creative.FrameWidth {
		t.Errorf("ancho = %d", media.width)
	}
}

func TestFrames_RejectsBeforeDownloading(t *testing.T) {
	r, media := newFrameReader(map[string][]byte{})
	for _, req := range []creative.FrameRequest{{Key: "uploads/foto.jpg"}, {Key: "../x.mp4"}} {
		if _, err := r.Frames(context.Background(), req); domain.KindOf(err) != domain.KindInvalidInput {
			t.Errorf("%s: err = %v", req.Key, err)
		}
	}
	if media.times != nil {
		t.Error("no tendría que haber sacado cuadros")
	}
}

func TestFrames_MissingFileIsNotFound(t *testing.T) {
	r, _ := newFrameReader(map[string][]byte{})
	if _, err := r.Frames(context.Background(), creative.FrameRequest{Key: "uploads/no.mp4"}); !errors.Is(err, creative.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestFrames_FileWithoutImageIsInvalid(t *testing.T) {
	r, _ := newFrameReader(map[string][]byte{"uploads/solo-audio.mp4": []byte("audio:5s")})
	if _, err := r.Frames(context.Background(), creative.FrameRequest{Key: "uploads/solo-audio.mp4"}); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("err = %v", err)
	}
}

func TestFrames_FFmpegFailureIsUpstream(t *testing.T) {
	r, media := newFrameReader(map[string][]byte{"uploads/clip.mp4": []byte("video:4s")})
	media.fail = errors.New("ffmpeg: roto")
	if _, err := r.Frames(context.Background(), creative.FrameRequest{Key: "uploads/clip.mp4"}); domain.KindOf(err) != domain.KindUpstream {
		t.Fatalf("err = %v", err)
	}
}

func TestFrames_CancelledWhileWaitingDoesNothing(t *testing.T) {
	r, media := newFrameReader(map[string][]byte{"uploads/clip.mp4": []byte("video:4s")})
	r.busy <- struct{}{} // otro pedido está trabajando
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := r.Frames(ctx, creative.FrameRequest{Key: "uploads/clip.mp4"})

	if !errors.Is(err, context.Canceled) || media.times != nil {
		t.Fatalf("err = %v, cuadros = %v", err, media.times)
	}
}

func TestFrames_UnreadableFileIsInvalidInput(t *testing.T) {
	r, _ := newFrameReader(map[string][]byte{"uploads/roto.mp4": []byte("basura")})
	if _, err := r.Frames(context.Background(), creative.FrameRequest{Key: "uploads/roto.mp4"}); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("err = %v", err)
	}
}
