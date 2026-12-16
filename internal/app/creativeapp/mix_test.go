package creativeapp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// memBucket es un bucket en memoria con contenido.
type memBucket struct {
	fakeObjects
	files map[string][]byte
	puts  map[string]string // clave → content type
}

func newMemBucket(files map[string][]byte) *memBucket {
	return &memBucket{files: files, puts: map[string]string{}}
}

func (b *memBucket) Get(_ context.Context, key string) (io.ReadCloser, creative.Object, error) {
	data, ok := b.files[key]
	if !ok {
		return nil, creative.Object{}, domain.NewError(domain.KindNotFound, "fake", creative.ErrNotFound)
	}
	return io.NopCloser(bytes.NewReader(data)), creative.Object{Key: key, Size: int64(len(data))}, nil
}

func (b *memBucket) Stat(_ context.Context, key string) (creative.Object, error) {
	data, ok := b.files[key]
	if !ok {
		return creative.Object{}, domain.NewError(domain.KindNotFound, "fake", creative.ErrNotFound)
	}
	return creative.Object{Key: key, Size: int64(len(data))}, nil
}

func (b *memBucket) Put(_ context.Context, key string, body io.Reader, _ int64, contentType string) error {
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	b.files[key], b.puts[key] = data, contentType
	return nil
}

// fakeMedia lee la "info" del contenido del archivo: "video:15s",
// "audio:3s", y la mezcla escribe "final".
type fakeMedia struct {
	specs []creative.MixSpec
	fail  error
}

func (f *fakeMedia) Probe(_ context.Context, path string) (creative.MediaInfo, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return creative.MediaInfo{}, err
	}
	kind, dur, _ := strings.Cut(string(data), ":")
	d, err := time.ParseDuration(dur)
	if err != nil {
		return creative.MediaInfo{}, err
	}
	return creative.MediaInfo{Duration: d, HasVideo: kind == "video", HasAudio: kind == "audio"}, nil
}

func (f *fakeMedia) Mix(_ context.Context, spec creative.MixSpec) error {
	f.specs = append(f.specs, spec)
	if f.fail != nil {
		return f.fail
	}
	return os.WriteFile(spec.OutPath, []byte("final"), 0o600)
}

type fakeRecs map[int64]registry.Status

func (f fakeRecs) GetRecommendation(_ context.Context, id int64) (registry.Recommendation, error) {
	s, ok := f[id]
	if !ok {
		return registry.Recommendation{}, domain.NewError(domain.KindNotFound, "fake", errors.New("no existe"))
	}
	return registry.Recommendation{ID: id, Status: s}, nil
}

type mixFixture struct {
	bucket *memBucket
	media  *fakeMedia
	store  *fakeStore
	mixer  *Mixer
}

func newMixFixture(t *testing.T) *mixFixture {
	t.Helper()
	f := &mixFixture{
		bucket: newMemBucket(map[string][]byte{
			"videos/13/raw.mp4":  []byte("video:15s"),
			"audio/13/voice.mp3": []byte("audio:12s"),
			"music/playa.mp3":    []byte("audio:40s"),
		}),
		media: &fakeMedia{},
		store: &fakeStore{ads: map[string][]string{}},
	}
	f.mixer = NewMixer(MixDeps{Objects: f.bucket, Store: f.store,
		Recs: fakeRecs{13: registry.StatusApproved, 14: registry.StatusRejected}, Media: f.media, TempDir: t.TempDir()})
	return f
}

func TestMix_MusicGoesToFinalWithSignedLink(t *testing.T) {
	f := newMixFixture(t)
	got, err := f.mixer.Mix(context.Background(), creative.MixRequest{RecommendationID: 13, Mode: "music", MusicKey: "music/playa.mp3"})
	if err != nil {
		t.Fatal(err)
	}
	if got.FinalKey != "final/13/final.mp4" || got.Duration != 15*time.Second || got.Size != 5 || got.Replaced {
		t.Errorf("mixed = %+v", got)
	}
	if !strings.Contains(got.URL, "final/13/final.mp4") {
		t.Errorf("url = %q", got.URL)
	}
	if string(f.bucket.files["final/13/final.mp4"]) != "final" || f.bucket.puts["final/13/final.mp4"] != "video/mp4" {
		t.Errorf("no subió el final: %q %q", f.bucket.files["final/13/final.mp4"], f.bucket.puts["final/13/final.mp4"])
	}
	spec := f.media.specs[0]
	if len(spec.Tracks) != 1 || !spec.Tracks[0].Loop || spec.Tracks[0].Volume != creative.MusicVolume || spec.Duration != 15*time.Second {
		t.Errorf("spec = %+v", spec)
	}
}

func TestMix_VoiceWithMusicBed(t *testing.T) {
	f := newMixFixture(t)
	if _, err := f.mixer.Mix(context.Background(), creative.MixRequest{RecommendationID: 13, Mode: "voice", MusicKey: "music/playa.mp3"}); err != nil {
		t.Fatal(err)
	}
	tracks := f.media.specs[0].Tracks
	if len(tracks) != 2 || tracks[0].Volume != creative.VoiceVolume || tracks[1].Volume != creative.BedVolume {
		t.Errorf("tracks = %+v", tracks)
	}
}

func TestMix_RefusesVoiceLongerThanVideo(t *testing.T) {
	f := newMixFixture(t)
	f.bucket.files["audio/13/voice.mp3"] = []byte("audio:20s")
	_, err := f.mixer.Mix(context.Background(), creative.MixRequest{RecommendationID: 13, Mode: "voice"})
	if !errors.Is(err, creative.ErrVoiceTooLong) || domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("err = %v", err)
	}
	if len(f.media.specs) != 0 {
		t.Error("no tendría que mezclar")
	}
}

func TestMix_RefusesFinalUsedByAnAd(t *testing.T) {
	f := newMixFixture(t)
	f.store.ads["final/13/final.mp4"] = []string{"120000000000400"}
	_, err := f.mixer.Mix(context.Background(), creative.MixRequest{RecommendationID: 13, Mode: "music", MusicKey: "music/playa.mp3"})
	if !errors.Is(err, creative.ErrFinalInUse) {
		t.Fatalf("err = %v", err)
	}
}

func TestMix_ReplacesAnUnusedFinal(t *testing.T) {
	f := newMixFixture(t)
	f.bucket.files["final/13/final.mp4"] = []byte("viejo")
	got, err := f.mixer.Mix(context.Background(), creative.MixRequest{RecommendationID: 13, Mode: "music", MusicKey: "music/playa.mp3"})
	if err != nil || !got.Replaced || string(f.bucket.files["final/13/final.mp4"]) != "final" {
		t.Fatalf("got = %+v, err = %v", got, err)
	}
}

func TestMix_RefusesRejectedOrMissingRecommendation(t *testing.T) {
	f := newMixFixture(t)
	_, err := f.mixer.Mix(context.Background(), creative.MixRequest{RecommendationID: 14, Mode: "voice"})
	if !errors.Is(err, creative.ErrInvalidMix) {
		t.Errorf("rechazada: err = %v", err)
	}
	_, err = f.mixer.Mix(context.Background(), creative.MixRequest{RecommendationID: 99, Mode: "voice"})
	if domain.KindOf(err) != domain.KindNotFound {
		t.Errorf("inexistente: err = %v", err)
	}
}

func TestMix_MissingRawVideoIsNotFound(t *testing.T) {
	f := newMixFixture(t)
	delete(f.bucket.files, "videos/13/raw.mp4")
	_, err := f.mixer.Mix(context.Background(), creative.MixRequest{RecommendationID: 13, Mode: "voice"})
	if !errors.Is(err, creative.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestMix_FFmpegFailureUploadsNothingAndCleansUp(t *testing.T) {
	f := newMixFixture(t)
	f.media.fail = errors.New("códec raro")
	_, err := f.mixer.Mix(context.Background(), creative.MixRequest{RecommendationID: 13, Mode: "voice"})
	if domain.KindOf(err) != domain.KindUpstream {
		t.Fatalf("err = %v", err)
	}
	if _, ok := f.bucket.files["final/13/final.mp4"]; ok {
		t.Error("no tendría que subir nada")
	}
	left, _ := filepath.Glob(filepath.Join(f.mixer.d.TempDir, "mix-*"))
	if len(left) != 0 {
		t.Errorf("quedaron temporales: %v", left)
	}
}

func TestMix_InvalidRequestTouchesNothing(t *testing.T) {
	f := newMixFixture(t)
	_, err := f.mixer.Mix(context.Background(), creative.MixRequest{RecommendationID: 13, Mode: "music"})
	if domain.KindOf(err) != domain.KindInvalidInput || len(f.media.specs) != 0 {
		t.Fatalf("err = %v", err)
	}
}
