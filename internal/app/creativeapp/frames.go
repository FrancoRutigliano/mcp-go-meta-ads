package creativeapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// framesTimeout acota bajar el video y sacar los cuadros.
const framesTimeout = 2 * time.Minute

// FrameExtractor es FFmpeg (lo implementa el adaptador ffmpeg).
type FrameExtractor interface {
	Probe(ctx context.Context, path string) (creative.MediaInfo, error)
	Frames(ctx context.Context, in string, times []time.Duration, dir string, width int) ([]string, error)
}

// FrameDeps son las piezas de la lectura de cuadros.
type FrameDeps struct {
	Objects ports.ObjectStore
	Media   FrameExtractor
	// TempDir es donde se baja el video ("" = el del sistema).
	TempDir string
}

// FrameReader saca cuadros de un video del bucket para que Duet lo revise
// (DECISIONES.md #56). Sólo lee: no escribe ni borra nada. Uno por vez, como
// la mezcla: es trabajo de CPU.
type FrameReader struct {
	d FrameDeps
	// busy deja pasar un pedido por vez; el que espera se va si lo cancelan.
	busy chan struct{}
}

// NewFrameReader arma la lectura de cuadros.
func NewFrameReader(d FrameDeps) *FrameReader {
	return &FrameReader{d: d, busy: make(chan struct{}, 1)}
}

// Frame es un cuadro: el momento del video y la imagen JPEG.
type Frame struct {
	At   time.Duration
	JPEG []byte
}

// FrameSet es lo que se ve de un video.
type FrameSet struct {
	Key    string
	Size   int64 // bytes del video
	Info   creative.MediaInfo
	Every  time.Duration
	Frames []Frame
}

// Frames baja el video, lo mira con ffprobe y saca los cuadros.
func (r *FrameReader) Frames(ctx context.Context, req creative.FrameRequest) (FrameSet, error) {
	const op = "creativeapp.Frames"
	req.Key = strings.TrimSpace(req.Key)
	if err := req.Validate(); err != nil {
		return FrameSet{}, invalid(op, err)
	}
	select {
	case r.busy <- struct{}{}:
		defer func() { <-r.busy }()
	case <-ctx.Done():
		return FrameSet{}, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, framesTimeout)
	defer cancel()
	dir, err := os.MkdirTemp(r.d.TempDir, "frames-*")
	if err != nil {
		return FrameSet{}, fmt.Errorf("%s: carpeta temporal: %w", op, err)
	}
	defer os.RemoveAll(dir)

	video, size, err := downloadObject(ctx, r.d.Objects, req.Key, filepath.Join(dir, "video"+filepath.Ext(req.Key)), op)
	if err != nil {
		return FrameSet{}, err
	}
	info, err := r.d.Media.Probe(ctx, video)
	if err != nil {
		if ctx.Err() != nil {
			return FrameSet{}, ctx.Err()
		}
		// ffprobe no lo pudo leer: el archivo está roto o no es un video.
		return FrameSet{}, invalid(op, fmt.Errorf("%w: %s no se puede leer como video: %v", creative.ErrInvalidFrames, req.Key, err))
	}
	if !info.HasVideo {
		return FrameSet{}, invalid(op, fmt.Errorf("%w: %s no tiene imagen", creative.ErrInvalidFrames, req.Key))
	}
	every, times := creative.FramePlan(info.Duration, req.Every)
	frames, err := r.extract(ctx, op, video, times, dir)
	if err != nil {
		return FrameSet{}, err
	}
	return FrameSet{Key: req.Key, Size: size, Info: info, Every: every, Frames: frames}, nil
}

func (r *FrameReader) extract(ctx context.Context, op, video string, times []time.Duration, dir string) ([]Frame, error) {
	paths, err := r.d.Media.Frames(ctx, video, times, dir, creative.FrameWidth)
	if err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("no se pudieron sacar los cuadros: %w", err))
	}
	frames := make([]Frame, 0, len(paths))
	for i, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("%s: leer el cuadro %d: %w", op, i+1, err)
		}
		frames = append(frames, Frame{At: times[i], JPEG: data})
	}
	return frames, nil
}
