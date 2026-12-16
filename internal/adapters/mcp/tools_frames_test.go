package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/mashats/meta-ads-manager/internal/app/creativeapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// oneVideo es un bucket con un solo video.
type oneVideo struct {
	ports.ObjectStore
	key string
}

func (b oneVideo) Get(_ context.Context, key string) (io.ReadCloser, creative.Object, error) {
	if key != b.key {
		return nil, creative.Object{}, domain.NewError(domain.KindNotFound, "fake", creative.ErrNotFound)
	}
	return io.NopCloser(bytes.NewReader([]byte("12345"))), creative.Object{Key: key, Size: 5}, nil
}

// portraitPhone es un video de iPhone de 8 s, acostado y girado.
type portraitPhone struct{}

func (portraitPhone) Probe(context.Context, string) (creative.MediaInfo, error) {
	return creative.MediaInfo{Duration: 8 * time.Second, HasVideo: true, HasAudio: true,
		Width: 1920, Height: 1080, FPS: 29.97, Rotation: -90}, nil
}

func (portraitPhone) Frames(_ context.Context, _ string, times []time.Duration, dir string, _ int) ([]string, error) {
	var out []string
	for i := range times {
		p := filepath.Join(dir, "f"+string(rune('a'+i))+".jpg")
		if err := os.WriteFile(p, []byte{0xFF, 0xD8, byte(i)}, 0o600); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func TestCreativeFramesTool_JSONThenOneImagePerFrame(t *testing.T) {
	r := creativeapp.NewFrameReader(creativeapp.FrameDeps{Objects: oneVideo{key: "uploads/clip.mp4"}, Media: portraitPhone{}})

	env, res := callTool(t, creativeFramesHandler(r), map[string]any{"key": "uploads/clip.mp4", "every_seconds": 2.0})

	if !env.OK {
		t.Fatalf("error = %+v", env.Error)
	}
	data := string(env.Data)
	for _, want := range []string{`"width":1080`, `"height":1920`, `"fps":29.97`, `"has_audio":true`, `"duration_seconds":8`,
		`"every_seconds":2`, `{"at_seconds":1,"index":1}`, `{"at_seconds":7,"index":4}`} {
		if !strings.Contains(data, want) {
			t.Errorf("falta %s en %s", want, data)
		}
	}
	if len(res.Content) != 5 {
		t.Fatalf("contenido = %d partes, quería JSON + 4 imágenes", len(res.Content))
	}
	img, ok := res.Content[4].(mcp.ImageContent)
	if !ok || img.MIMEType != "image/jpeg" || img.Data != base64.StdEncoding.EncodeToString([]byte{0xFF, 0xD8, 3}) {
		t.Fatalf("última imagen = %+v", res.Content[4])
	}
}

func TestCreativeFramesTool_RejectsBadInterval(t *testing.T) {
	r := creativeapp.NewFrameReader(creativeapp.FrameDeps{Objects: oneVideo{}, Media: portraitPhone{}})
	for _, every := range []float64{-1, 61, 0.1, 1e-10} {
		if env, _ := callTool(t, creativeFramesHandler(r), map[string]any{"key": "uploads/clip.mp4", "every_seconds": every}); env.OK {
			t.Errorf("every_seconds %v tendría que rechazarse", every)
		}
	}
}

func TestCreativeFramesTool_NotAVideo(t *testing.T) {
	r := creativeapp.NewFrameReader(creativeapp.FrameDeps{Objects: oneVideo{}, Media: portraitPhone{}})
	env, _ := callTool(t, creativeFramesHandler(r), map[string]any{"key": "uploads/foto.jpg"})
	if env.OK || !strings.Contains(env.Error.Message, "no es un video") {
		t.Fatalf("error = %+v", env.Error)
	}
}
