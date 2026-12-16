package mcp

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/creativeapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

type mixBucket struct {
	crObjects
	files map[string][]byte
}

func (b *mixBucket) Get(_ context.Context, key string) (io.ReadCloser, creative.Object, error) {
	data, ok := b.files[key]
	if !ok {
		return nil, creative.Object{}, domain.NewError(domain.KindNotFound, "fake", creative.ErrNotFound)
	}
	return io.NopCloser(bytes.NewReader(data)), creative.Object{Key: key}, nil
}

func (b *mixBucket) Stat(_ context.Context, key string) (creative.Object, error) {
	if _, ok := b.files[key]; !ok {
		return creative.Object{}, domain.NewError(domain.KindNotFound, "fake", creative.ErrNotFound)
	}
	return creative.Object{Key: key}, nil
}

func (b *mixBucket) Put(_ context.Context, key string, body io.Reader, _ int64, _ string) error {
	data, err := io.ReadAll(body)
	b.files[key] = data
	return err
}

// mixMedia: los videos duran 10 s y los audios 5 s.
type mixMedia struct{}

func (mixMedia) Probe(_ context.Context, path string) (creative.MediaInfo, error) {
	if strings.HasSuffix(path, "raw.mp4") {
		return creative.MediaInfo{Duration: 10 * time.Second, HasVideo: true}, nil
	}
	return creative.MediaInfo{Duration: 5 * time.Second, HasAudio: true}, nil
}

func (mixMedia) Mix(_ context.Context, s creative.MixSpec) error {
	return os.WriteFile(s.OutPath, []byte("final-mezclado"), 0o600)
}

type mixRecs struct{}

func (mixRecs) GetRecommendation(_ context.Context, id int64) (registry.Recommendation, error) {
	return registry.Recommendation{ID: id, Status: registry.StatusApproved}, nil
}

func TestMixCreativeAudioTool_MixesAndPointsToProposeNewAd(t *testing.T) {
	bucket := &mixBucket{files: map[string][]byte{"videos/7/raw.mp4": []byte("v"), "music/playa.mp3": []byte("m")}}
	m := creativeapp.NewMixer(creativeapp.MixDeps{Objects: bucket, Store: &crStore{}, Recs: mixRecs{}, Media: mixMedia{}, TempDir: t.TempDir()})
	env, _ := callTool(t, mixCreativeAudioHandler(m), map[string]any{"recommendation_id": float64(7), "mode": "music", "music_key": "music/playa.mp3"})
	data := string(env.Data)
	for _, want := range []string{`"final_key":"final/7/final.mp4"`, `"duration_seconds":10`, `"mode":"music"`,
		`"view_url":"https://bucket.example/final/7/final.mp4?sig"`, "creative_key=final/7/final.mp4", `"replaced":false`} {
		if !strings.Contains(data, want) {
			t.Errorf("falta %s en %s", want, data)
		}
	}
	if string(bucket.files["final/7/final.mp4"]) != "final-mezclado" {
		t.Error("no subió el final")
	}
}

func TestMixCreativeAudioTool_ExplainsRefusals(t *testing.T) {
	bucket := &mixBucket{files: map[string][]byte{"videos/13/raw.mp4": []byte("v")}}
	m := creativeapp.NewMixer(creativeapp.MixDeps{Objects: bucket, Store: &crStore{}, Recs: mixRecs{}, Media: mixMedia{}, TempDir: t.TempDir()})
	inUse, _ := callTool(t, mixCreativeAudioHandler(m), map[string]any{"recommendation_id": float64(13), "mode": "voice"})
	if inUse.OK || !strings.Contains(inUse.Error.Message, "ya lo usa un anuncio") {
		t.Fatalf("final en uso: %+v", inUse.Error)
	}
	noMusic, _ := callTool(t, mixCreativeAudioHandler(m), map[string]any{"recommendation_id": float64(7), "mode": "music"})
	if noMusic.OK || !strings.Contains(noMusic.Error.Message, "music/") {
		t.Fatalf("sin música: %+v", noMusic.Error)
	}
}
