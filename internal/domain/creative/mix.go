package creative

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// AudioMode es qué se le pone de sonido al video crudo (DECISIONES.md #50).
type AudioMode string

const (
	// AudioMusic: una pista de music/ reemplaza el sonido del video.
	AudioMusic AudioMode = "music"
	// AudioVoice: la voz en off audio/{id}/voice.mp3, con una pista de music/
	// de fondo si se pide.
	AudioVoice AudioMode = "voice"
)

// Volúmenes y límites de la mezcla.
const (
	// MusicVolume es la música sola.
	MusicVolume = 1.0
	// BedVolume es la música de fondo debajo de la voz.
	BedVolume = 0.15
	// VoiceVolume es la voz en off.
	VoiceVolume = 1.0
	// FadeOut es lo que tarda el sonido en apagarse al final del video.
	FadeOut = time.Second
	// MaxVoiceOverhang es cuánto puede pasarse la voz del largo del video.
	MaxVoiceOverhang = 500 * time.Millisecond
	// MaxVideoDuration es el video más largo que se mezcla (Reels: 90 s).
	MaxVideoDuration = 3 * time.Minute
	// MaxMixInputBytes es el archivo más grande que se baja para mezclar.
	MaxMixInputBytes = 200 << 20
)

var (
	// ErrInvalidMix: el pedido de mezcla está mal armado.
	ErrInvalidMix = errors.New("pedido de mezcla inválido")
	// ErrVoiceTooLong: la voz dura más que el video.
	ErrVoiceTooLong = errors.New("la voz dura más que el video")
	// ErrFinalInUse: el video final ya lo usa un anuncio y no se pisa.
	ErrFinalInUse = errors.New("el video final ya lo usa un anuncio")
	// ErrNoVideoStream: el archivo de video no tiene imagen.
	ErrNoVideoStream = errors.New("el archivo no tiene video")
	// ErrNoAudioStream: el archivo de audio no tiene sonido.
	ErrNoAudioStream = errors.New("el archivo no tiene audio")
	// ErrMediaTooLong: el video pasa el largo máximo.
	ErrMediaTooLong = errors.New("el video es demasiado largo")
	// ErrTooLarge: el archivo pasa el tamaño máximo para mezclar.
	ErrTooLarge = errors.New("el archivo es demasiado grande para mezclar")
)

// MixRequest es poner música o voz al video crudo de una recomendación.
type MixRequest struct {
	RecommendationID int64
	Mode             AudioMode
	// MusicKey es una pista de music/. Obligatoria con música; opcional con voz.
	MusicKey string
}

// Normalize saca espacios y pasa el modo a minúsculas.
func (r MixRequest) Normalize() MixRequest {
	r.Mode = AudioMode(strings.ToLower(strings.TrimSpace(string(r.Mode))))
	r.MusicKey = strings.TrimSpace(r.MusicKey)
	return r
}

// Validate revisa el pedido ya normalizado.
func (r MixRequest) Validate() error {
	if r.RecommendationID <= 0 {
		return fmt.Errorf("%w: recommendation_id tiene que ser positivo", ErrInvalidMix)
	}
	switch r.Mode {
	case AudioMusic:
		if r.MusicKey == "" {
			return fmt.Errorf("%w: con música hay que elegir una pista de %s", ErrInvalidMix, PrefixMusic)
		}
	case AudioVoice:
		if r.MusicKey == "" {
			return nil
		}
	default:
		return fmt.Errorf("%w: el modo tiene que ser %s o %s", ErrInvalidMix, AudioMusic, AudioVoice)
	}
	if !strings.HasPrefix(r.MusicKey, PrefixMusic) {
		return fmt.Errorf("%w: la música tiene que estar en %s", ErrInvalidMix, PrefixMusic)
	}
	return ValidateKey(r.MusicKey)
}

// VideoKey es el video crudo de la recomendación.
func (r MixRequest) VideoKey() string { return VideoKey(r.RecommendationID) }

// FinalKey es donde queda el video con sonido.
func (r MixRequest) FinalKey() string { return FinalKey(r.RecommendationID) }

// TrackSource es una pista a bajar del bucket y su volumen en la mezcla.
type TrackSource struct {
	Key    string
	Volume float64
	// Loop: la pista se repite si es más corta que el video (música).
	Loop bool
	// Voice: es la voz en off; no puede pasarse del largo del video.
	Voice bool
}

// Tracks son las pistas de la mezcla, la voz primero.
func (r MixRequest) Tracks() []TrackSource {
	if r.Mode == AudioMusic {
		return []TrackSource{{Key: r.MusicKey, Volume: MusicVolume, Loop: true}}
	}
	tracks := []TrackSource{{Key: AudioKey(r.RecommendationID), Volume: VoiceVolume, Voice: true}}
	if r.MusicKey != "" {
		tracks = append(tracks, TrackSource{Key: r.MusicKey, Volume: BedVolume, Loop: true})
	}
	return tracks
}

// MediaInfo es lo que dice ffprobe de un archivo.
type MediaInfo struct {
	Duration time.Duration
	HasVideo bool
	HasAudio bool
	// Del primer stream de video: tamaño guardado, cuadros por segundo y
	// rotación en grados (los videos de celular vienen girados).
	Width, Height int
	FPS           float64
	Rotation      int
}

// MixTrack es una pista ya bajada a disco.
type MixTrack struct {
	Path   string
	Volume float64
	Loop   bool
}

// MixSpec es la mezcla a hacer con archivos locales.
type MixSpec struct {
	VideoPath string
	Tracks    []MixTrack
	// Duration es el largo del video: el sonido se corta ahí.
	Duration time.Duration
	OutPath  string
}

// Validate revisa la mezcla antes de llamar a FFmpeg.
func (s MixSpec) Validate() error {
	switch {
	case s.VideoPath == "" || s.OutPath == "":
		return fmt.Errorf("%w: faltan el video o la salida", ErrInvalidMix)
	case len(s.Tracks) == 0:
		return fmt.Errorf("%w: no hay pistas de audio", ErrInvalidMix)
	case s.Duration <= 0 || s.Duration > MaxVideoDuration:
		return fmt.Errorf("%w: el largo tiene que ser de 0 a %s", ErrInvalidMix, MaxVideoDuration)
	}
	for _, t := range s.Tracks {
		if t.Path == "" || t.Volume <= 0 || t.Volume > 2 {
			return fmt.Errorf("%w: pista sin archivo o con volumen fuera de rango", ErrInvalidMix)
		}
	}
	return nil
}

// Fade es cuándo empieza y cuánto dura el fundido final: nunca más de la
// mitad del video.
func (s MixSpec) Fade() (start, length time.Duration) {
	length = min(FadeOut, s.Duration/2)
	return s.Duration - length, length
}

// CheckVideo revisa que el video crudo se pueda mezclar.
func CheckVideo(info MediaInfo) error {
	switch {
	case !info.HasVideo:
		return ErrNoVideoStream
	case info.Duration <= 0:
		return fmt.Errorf("%w: no se pudo leer cuánto dura", ErrNoVideoStream)
	case info.Duration > MaxVideoDuration:
		return fmt.Errorf("%w: dura %s y el máximo es %s", ErrMediaTooLong, info.Duration.Round(time.Second), MaxVideoDuration)
	}
	return nil
}

// CheckTrack revisa una pista contra el largo del video.
func CheckTrack(t TrackSource, info MediaInfo, video time.Duration) error {
	if !info.HasAudio {
		return fmt.Errorf("%w: %s", ErrNoAudioStream, t.Key)
	}
	if t.Voice && info.Duration > video+MaxVoiceOverhang {
		return fmt.Errorf("%w: la voz dura %s y el video %s", ErrVoiceTooLong,
			info.Duration.Round(100*time.Millisecond), video.Round(100*time.Millisecond))
	}
	return nil
}
