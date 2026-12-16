package creativeapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// mixTimeout acota bajar, mezclar y subir un video.
const mixTimeout = 4 * time.Minute

// MediaMixer es FFmpeg (lo implementa el adaptador ffmpeg).
type MediaMixer interface {
	Probe(ctx context.Context, path string) (creative.MediaInfo, error)
	Mix(ctx context.Context, spec creative.MixSpec) error
}

// RecommendationReader lee una recomendación del registro.
type RecommendationReader interface {
	GetRecommendation(ctx context.Context, id int64) (registry.Recommendation, error)
}

// MixDeps son las piezas de la mezcla.
type MixDeps struct {
	Objects ports.ObjectStore
	Store   ports.CreativeStore
	Recs    RecommendationReader
	Media   MediaMixer
	// TempDir es donde se bajan los archivos ("" = el del sistema).
	TempDir string
}

// Mixer pone música o voz al video crudo de una recomendación y deja el
// resultado en final/{id}/final.mp4 (DECISIONES.md #50). No gasta plata ni
// toca Meta. Hace una mezcla por vez: es trabajo de CPU.
type Mixer struct {
	d  MixDeps
	mu sync.Mutex
}

// NewMixer arma la mezcla.
func NewMixer(d MixDeps) *Mixer { return &Mixer{d: d} }

// Mixed es el video final.
type Mixed struct {
	Request  creative.MixRequest
	FinalKey string
	Duration time.Duration
	Size     int64
	URL      string // firmado, vence en ViewURLTTL
	// Replaced: ya había un final y se pisó (ningún anuncio lo usaba).
	Replaced bool
}

// Mix baja el video y las pistas, los mezcla con FFmpeg y sube el final.
func (m *Mixer) Mix(ctx context.Context, req creative.MixRequest) (Mixed, error) {
	const op = "creativeapp.Mix"
	req = req.Normalize()
	if err := req.Validate(); err != nil {
		return Mixed{}, invalid(op, err)
	}
	if err := m.checkRecommendation(ctx, op, req.RecommendationID); err != nil {
		return Mixed{}, err
	}
	replaced, err := m.checkFinalFree(ctx, op, req.FinalKey())
	if err != nil {
		return Mixed{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, mixTimeout)
	defer cancel()
	dir, err := os.MkdirTemp(m.d.TempDir, "mix-*")
	if err != nil {
		return Mixed{}, fmt.Errorf("%s: carpeta temporal: %w", op, err)
	}
	defer os.RemoveAll(dir)

	spec, err := m.prepare(ctx, op, req, dir)
	if err != nil {
		return Mixed{}, err
	}
	if err := m.d.Media.Mix(ctx, spec); err != nil {
		return Mixed{}, domain.NewError(domain.KindUpstream, op, fmt.Errorf("no se pudo mezclar: %w", err))
	}
	return m.upload(ctx, op, req, spec, replaced)
}

// checkRecommendation: la carpeta es de una recomendación que existe y que
// Franco no rechazó.
func (m *Mixer) checkRecommendation(ctx context.Context, op string, id int64) error {
	rec, err := m.d.Recs.GetRecommendation(ctx, id)
	if err != nil {
		return err
	}
	if rec.Status == registry.StatusRejected {
		return invalid(op, fmt.Errorf("%w: la recomendación %d fue rechazada", creative.ErrInvalidMix, id))
	}
	return nil
}

// checkFinalFree: no se pisa un final que ya usa un anuncio. Devuelve si ya
// había uno.
func (m *Mixer) checkFinalFree(ctx context.Context, op, key string) (bool, error) {
	usedBy, err := m.d.Store.CreativeAds(ctx)
	if err != nil {
		return false, err
	}
	if ads := usedBy[key]; len(ads) > 0 {
		return false, invalid(op, fmt.Errorf("%w (anuncios %v): proponé otra recomendación", creative.ErrFinalInUse, ads))
	}
	_, err = m.d.Objects.Stat(ctx, key)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, creative.ErrNotFound):
		return false, nil
	default:
		return false, err
	}
}

// prepare baja los archivos y revisa que se puedan mezclar.
func (m *Mixer) prepare(ctx context.Context, op string, req creative.MixRequest, dir string) (creative.MixSpec, error) {
	video, err := m.download(ctx, req.VideoKey(), filepath.Join(dir, "raw.mp4"))
	if err != nil {
		return creative.MixSpec{}, err
	}
	info, err := m.d.Media.Probe(ctx, video)
	if err != nil {
		return creative.MixSpec{}, domain.NewError(domain.KindUpstream, op, err)
	}
	if err := creative.CheckVideo(info); err != nil {
		return creative.MixSpec{}, invalid(op, fmt.Errorf("%s: %w", req.VideoKey(), err))
	}
	spec := creative.MixSpec{VideoPath: video, Duration: info.Duration, OutPath: filepath.Join(dir, "final.mp4")}
	for i, t := range req.Tracks() {
		path, err := m.download(ctx, t.Key, filepath.Join(dir, fmt.Sprintf("track-%d%s", i, filepath.Ext(t.Key))))
		if err != nil {
			return creative.MixSpec{}, err
		}
		trackInfo, err := m.d.Media.Probe(ctx, path)
		if err != nil {
			return creative.MixSpec{}, domain.NewError(domain.KindUpstream, op, err)
		}
		if err := creative.CheckTrack(t, trackInfo, info.Duration); err != nil {
			return creative.MixSpec{}, invalid(op, err)
		}
		spec.Tracks = append(spec.Tracks, creative.MixTrack{Path: path, Volume: t.Volume, Loop: t.Loop})
	}
	return spec, nil
}

// download baja un archivo del bucket a disco, con tope de tamaño.
func (m *Mixer) download(ctx context.Context, key, path string) (string, error) {
	p, _, err := downloadObject(ctx, m.d.Objects, key, path, "creativeapp.Mix")
	return p, err
}

// downloadObject baja key a path y devuelve la ruta y el tamaño. Rechaza los
// archivos de más de MaxMixInputBytes.
func downloadObject(ctx context.Context, objects ports.ObjectStore, key, path, op string) (string, int64, error) {
	body, _, err := objects.Get(ctx, key)
	if err != nil {
		return "", 0, err
	}
	defer body.Close()
	f, err := os.Create(path)
	if err != nil {
		return "", 0, fmt.Errorf("guardar %s: %w", key, err)
	}
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(body, creative.MaxMixInputBytes+1))
	if err != nil {
		return "", 0, fmt.Errorf("bajar %s: %w", key, err)
	}
	if n > creative.MaxMixInputBytes {
		return "", 0, invalid(op, fmt.Errorf("%w: %s pasa los %s", creative.ErrTooLarge, key, creative.SizeText(creative.MaxMixInputBytes)))
	}
	return path, n, nil
}

// upload sube el final y devuelve un link para verlo.
func (m *Mixer) upload(ctx context.Context, op string, req creative.MixRequest, spec creative.MixSpec, replaced bool) (Mixed, error) {
	f, err := os.Open(spec.OutPath)
	if err != nil {
		return Mixed{}, fmt.Errorf("%s: leer el final: %w", op, err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return Mixed{}, fmt.Errorf("%s: leer el final: %w", op, err)
	}
	key := req.FinalKey()
	if err := m.d.Objects.Put(ctx, key, f, st.Size(), "video/mp4"); err != nil {
		return Mixed{}, err
	}
	url, err := m.d.Objects.PresignGet(ctx, key, ViewURLTTL)
	if err != nil {
		return Mixed{}, err
	}
	return Mixed{Request: req, FinalKey: key, Duration: spec.Duration, Size: st.Size(), URL: url, Replaced: replaced}, nil
}
