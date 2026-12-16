package ffmpeg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

func TestMixArgs_VoiceWithMusicBed(t *testing.T) {
	spec := creative.MixSpec{
		VideoPath: "/t/raw.mp4", OutPath: "/t/final.mp4", Duration: 15 * time.Second,
		Tracks: []creative.MixTrack{{Path: "/t/voice.mp3", Volume: 1}, {Path: "/t/bed.mp3", Volume: 0.15, Loop: true}},
	}
	got := strings.Join(mixArgs(spec), " ")
	for _, want := range []string{
		"-i /t/raw.mp4 -i /t/voice.mp3 -stream_loop -1 -i /t/bed.mp3",
		"[1:a]aresample=48000,aformat=channel_layouts=stereo,volume=1.000,apad[a0];",
		"[2:a]aresample=48000,aformat=channel_layouts=stereo,volume=0.150,apad[a1];",
		"[a0][a1]amix=inputs=2:duration=first:normalize=0[mix];",
		"[mix]atrim=0:15.000,loudnorm=I=-14:TP=-1.5:LRA=11,aresample=48000,afade=t=out:st=14.000:d=1.000[out]",
		"-map 0:v:0 -map [out] -c:v copy -c:a aac",
		"-t 15.000 -movflags +faststart /t/final.mp4",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q en\n%s", want, got)
		}
	}
}

func TestMixArgs_SingleTrackSkipsAmix(t *testing.T) {
	spec := creative.MixSpec{VideoPath: "v", OutPath: "o", Duration: 10 * time.Second,
		Tracks: []creative.MixTrack{{Path: "m", Volume: 1, Loop: true}}}
	got := strings.Join(mixArgs(spec), " ")
	if strings.Contains(got, "amix") || !strings.Contains(got, "[a0]atrim=0:10.000") {
		t.Errorf("una pista sola no se mezcla:\n%s", got)
	}
}

func TestParseProbe(t *testing.T) {
	info, err := parseProbe([]byte(`{"streams":[{"codec_type":"video"},{"codec_type":"audio"}],"format":{"duration":"15.040000"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasVideo || !info.HasAudio || info.Duration != 15040*time.Millisecond {
		t.Errorf("info = %+v", info)
	}
	if _, err := parseProbe([]byte(`{"format":{"duration":"x"}}`)); err == nil {
		t.Error("largo ilegible tendría que fallar")
	}
	if _, err := parseProbe([]byte(`no`)); err == nil {
		t.Error("json roto tendría que fallar")
	}
}

func TestMix_RejectsInvalidSpecWithoutRunning(t *testing.T) {
	m := &Mixer{ffmpeg: "/no/existe", ffprobe: "/no/existe"}
	if err := m.Mix(context.Background(), creative.MixSpec{}); !errors.Is(err, creative.ErrInvalidMix) {
		t.Errorf("err = %v", err)
	}
}

// TestMix_RealFFmpeg genera un video y dos audios de prueba con ffmpeg y los
// mezcla de verdad. Se saltea si ffmpeg no está instalado.
func TestMix_RealFFmpeg(t *testing.T) {
	m, err := Find()
	if err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir := t.TempDir()
	video, voice, music := filepath.Join(dir, "raw.mp4"), filepath.Join(dir, "voice.mp3"), filepath.Join(dir, "music.mp3")
	gen := [][]string{
		{"-f", "lavfi", "-i", "testsrc=size=320x568:rate=30:duration=4", "-f", "lavfi", "-i", "sine=frequency=200:duration=4",
			"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", video},
		{"-f", "lavfi", "-i", "sine=frequency=440:duration=3", voice},
		{"-f", "lavfi", "-i", "sine=frequency=660:duration=1.5", music},
	}
	for _, g := range gen {
		if _, err := run(ctx, m.ffmpeg, append([]string{"-hide_banner", "-loglevel", "error", "-y"}, g...)...); err != nil {
			t.Fatalf("generar prueba: %v", err)
		}
	}
	raw, err := m.Probe(ctx, video)
	if err != nil || !raw.HasVideo || raw.Duration < 3900*time.Millisecond {
		t.Fatalf("probe video = %+v, %v", raw, err)
	}
	out := filepath.Join(dir, "final.mp4")
	spec := creative.MixSpec{VideoPath: video, OutPath: out, Duration: raw.Duration, Tracks: []creative.MixTrack{
		{Path: voice, Volume: 1}, {Path: music, Volume: 0.15, Loop: true}}}
	if err := m.Mix(ctx, spec); err != nil {
		t.Fatalf("mix: %v", err)
	}
	final, err := m.Probe(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	if !final.HasVideo || !final.HasAudio {
		t.Errorf("final sin imagen o sin sonido: %+v", final)
	}
	if diff := final.Duration - raw.Duration; diff < -200*time.Millisecond || diff > 200*time.Millisecond {
		t.Errorf("largo final %s, video %s", final.Duration, raw.Duration)
	}
	if st, err := os.Stat(out); err != nil || st.Size() == 0 {
		t.Errorf("salida vacía: %v", err)
	}
	if v := m.Version(ctx); !strings.HasPrefix(v, "ffmpeg version") {
		t.Errorf("versión = %q", v)
	}
}
