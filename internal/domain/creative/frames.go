package creative

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
)

// Cuadros de un video del bucket para que Duet lo revise sin poder
// reproducirlo (DECISIONES.md #56). Sólo lectura.
const (
	// MaxFrames es el tope de cuadros por pedido: alcanzan para ver el video
	// y la respuesta no pesa de más.
	MaxFrames = 8
	// autoFrames es cuántos cuadros se sacan si no se pide un intervalo.
	autoFrames = 6
	// FrameWidth es el ancho de cada cuadro en píxeles (el alto sigue la proporción).
	FrameWidth = 480
	// minAutoEvery: en automático, no más de un cuadro por segundo.
	minAutoEvery = time.Second
	// MinFrameEvery y MaxFrameEvery acotan el intervalo pedido.
	MinFrameEvery = 500 * time.Millisecond
	MaxFrameEvery = time.Minute
)

// ErrInvalidFrames: el pedido de cuadros no se puede cumplir.
var ErrInvalidFrames = errors.New("pedido de cuadros inválido")

// videoExtensions son los videos que se pueden mirar.
var videoExtensions = map[string]bool{".mp4": true, ".mov": true, ".m4v": true, ".webm": true}

// FrameRequest es qué video mirar y cada cuánto (0 = automático).
type FrameRequest struct {
	Key   string
	Every time.Duration
}

// Validate revisa la clave y el intervalo.
func (r FrameRequest) Validate() error {
	if err := ValidateKey(r.Key); err != nil {
		return err
	}
	if !videoExtensions[strings.ToLower(path.Ext(r.Key))] {
		return fmt.Errorf("%w: %s no es un video (.mp4, .mov, .m4v o .webm)", ErrInvalidFrames, r.Key)
	}
	if r.Every != 0 && (r.Every < MinFrameEvery || r.Every > MaxFrameEvery) {
		return fmt.Errorf("%w: every_seconds va de %.1f a %.0f", ErrInvalidFrames, MinFrameEvery.Seconds(), MaxFrameEvery.Seconds())
	}
	return nil
}

// FramePlan dice cada cuánto se saca un cuadro y en qué momentos, cada uno
// en el medio de su tramo. En automático son autoFrames cuadros, no más de
// uno por segundo. Si el intervalo pedido daría más de MaxFrames, se reparten
// MaxFrames en todo el video.
func FramePlan(duration, every time.Duration) (time.Duration, []time.Duration) {
	if duration <= 0 {
		return 0, []time.Duration{0}
	}
	if every == 0 {
		every = max(duration/autoFrames, minAutoEvery)
	}
	if (duration+every-1)/every > MaxFrames {
		every = (duration + MaxFrames - 1) / MaxFrames // redondeado hacia arriba: los 8 cubren todo
	}
	var times []time.Duration
	for at := every / 2; at < duration && len(times) < MaxFrames; at += every {
		times = append(times, at)
	}
	return every, times
}

// DisplaySize es el tamaño como se ve el video: los del celular vienen
// acostados con una rotación de 90 grados.
func (i MediaInfo) DisplaySize() (width, height int) {
	switch i.Rotation {
	case 90, -90, 270, -270:
		return i.Height, i.Width
	}
	return i.Width, i.Height
}
