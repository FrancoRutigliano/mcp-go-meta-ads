// Package ffmpeg mezcla el sonido de los videos con los binarios ffmpeg y
// ffprobe (DECISIONES.md #50). El video no se recodifica: sólo el audio.
package ffmpeg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

const (
	// sampleRate y audioBitrate son los del audio final (AAC estéreo).
	sampleRate   = "48000"
	audioBitrate = "192k"
	// loudness deja el volumen parejo entre pistas, como piden las redes.
	loudness = "loudnorm=I=-14:TP=-1.5:LRA=11"
	// maxStderr es lo que se guarda del error de ffmpeg para explicarlo.
	maxStderr = 1500
)

// ErrNotInstalled: falta ffmpeg o ffprobe en el servidor.
var ErrNotInstalled = errors.New("ffmpeg no está instalado en el servidor")

// Mixer llama a ffmpeg y ffprobe.
type Mixer struct {
	ffmpeg  string
	ffprobe string
}

// Find busca los binarios en el PATH.
func Find() (*Mixer, error) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotInstalled, err)
	}
	probe, err := exec.LookPath("ffprobe")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotInstalled, err)
	}
	return &Mixer{ffmpeg: ff, ffprobe: probe}, nil
}

// Version es la primera línea de ffmpeg -version (para el log de arranque).
func (m *Mixer) Version(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, m.ffmpeg, "-hide_banner", "-version").Output()
	if err != nil {
		return "desconocida"
	}
	line, _, _ := strings.Cut(string(out), "\n")
	return strings.TrimSpace(line)
}

// Probe lee el largo del archivo y si tiene imagen y sonido.
func (m *Mixer) Probe(ctx context.Context, path string) (creative.MediaInfo, error) {
	out, err := run(ctx, m.ffprobe, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", "--", path)
	if err != nil {
		return creative.MediaInfo{}, fmt.Errorf("ffprobe: %w", err)
	}
	return parseProbe(out)
}

// Mix arma el video final: la imagen tal cual y el audio mezclado.
func (m *Mixer) Mix(ctx context.Context, spec creative.MixSpec) error {
	if err := spec.Validate(); err != nil {
		return err
	}
	if _, err := run(ctx, m.ffmpeg, mixArgs(spec)...); err != nil {
		return fmt.Errorf("ffmpeg: %w", err)
	}
	return nil
}

// mixArgs son los argumentos de ffmpeg. Cada pista pasa a 48 kHz estéreo con
// su volumen; las que se repiten entran con -stream_loop. Se mezclan, se
// cortan al largo del video, se empareja el volumen y se apaga al final.
func mixArgs(s creative.MixSpec) []string {
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-y", "-i", s.VideoPath}
	for _, t := range s.Tracks {
		if t.Loop {
			args = append(args, "-stream_loop", "-1")
		}
		args = append(args, "-i", t.Path)
	}
	args = append(args, "-filter_complex", filterGraph(s),
		"-map", "0:v:0", "-map", "[out]",
		"-c:v", "copy", "-c:a", "aac", "-b:a", audioBitrate, "-ar", sampleRate,
		"-t", seconds(s.Duration), "-movflags", "+faststart", s.OutPath)
	return args
}

func filterGraph(s creative.MixSpec) string {
	var b strings.Builder
	labels := make([]string, 0, len(s.Tracks))
	for i, t := range s.Tracks {
		label := "a" + strconv.Itoa(i)
		fmt.Fprintf(&b, "[%d:a]aresample=%s,aformat=channel_layouts=stereo,volume=%s,apad[%s];",
			i+1, sampleRate, strconv.FormatFloat(t.Volume, 'f', 3, 64), label)
		labels = append(labels, "["+label+"]")
	}
	mixed := labels[0]
	if len(labels) > 1 {
		fmt.Fprintf(&b, "%samix=inputs=%d:duration=first:normalize=0[mix];", strings.Join(labels, ""), len(labels))
		mixed = "[mix]"
	}
	start, length := s.Fade()
	fmt.Fprintf(&b, "%satrim=0:%s,%s,aresample=%s,afade=t=out:st=%s:d=%s[out]",
		mixed, seconds(s.Duration), loudness, sampleRate, seconds(start), seconds(length))
	return b.String()
}

func seconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', 3, 64)
}

type probeOutput struct {
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
	Streams []struct {
		CodecType string `json:"codec_type"`
	} `json:"streams"`
}

func parseProbe(out []byte) (creative.MediaInfo, error) {
	var p probeOutput
	if err := json.Unmarshal(out, &p); err != nil {
		return creative.MediaInfo{}, fmt.Errorf("ffprobe: respuesta ilegible: %w", err)
	}
	var info creative.MediaInfo
	for _, s := range p.Streams {
		switch s.CodecType {
		case "video":
			info.HasVideo = true
		case "audio":
			info.HasAudio = true
		}
	}
	if p.Format.Duration != "" {
		secs, err := strconv.ParseFloat(p.Format.Duration, 64)
		if err != nil {
			return creative.MediaInfo{}, fmt.Errorf("ffprobe: largo ilegible %q", p.Format.Duration)
		}
		info.Duration = time.Duration(secs * float64(time.Second))
	}
	return info, nil
}

// run ejecuta un binario y devuelve stdout; si falla, el error lleva el
// final de stderr.
func run(ctx context.Context, bin string, args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %s", err, tail(stderr.String()))
	}
	return stdout.Bytes(), nil
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > maxStderr {
		s = "…" + s[len(s)-maxStderr:]
	}
	return s
}
