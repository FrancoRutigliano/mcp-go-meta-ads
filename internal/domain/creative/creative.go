// Package creative son los archivos de los anuncios guardados en el bucket
// privado de Railway (videos, audios, música) y el borrado con aprobación de
// Franco (DECISIONES.md #48).
package creative

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Carpetas del bucket. Cada recomendación tiene la suya en videos, audio y
// final; music y voice-ref son compartidas; test es para pruebas.
const (
	PrefixVideos   = "videos/"
	PrefixAudio    = "audio/"
	PrefixFinal    = "final/"
	PrefixMusic    = "music/"
	PrefixVoiceRef = "voice-ref/"
	PrefixTest     = "test/"
	// PrefixUploads son las fotos y videos que sube Franco (DECISIONES.md #53).
	PrefixUploads = "uploads/"

	// MaxKeyLength es el largo máximo de una clave.
	MaxKeyLength = 512
)

var prefixes = []string{PrefixVideos, PrefixAudio, PrefixFinal, PrefixMusic, PrefixVoiceRef, PrefixTest, PrefixUploads}

// ErrInvalidKey: la clave no es una de las carpetas conocidas o está mal armada.
var ErrInvalidKey = errors.New("clave inválida")

// ErrNotFound: el archivo no está en el bucket.
var ErrNotFound = errors.New("el archivo no está en el bucket")

// VideoKey es el video crudo que genera Higgsfield para una recomendación.
func VideoKey(recommendationID int64) string {
	return recKey(PrefixVideos, recommendationID, "raw.mp4")
}

// AudioKey es la voz en off de una recomendación.
func AudioKey(recommendationID int64) string {
	return recKey(PrefixAudio, recommendationID, "voice.mp3")
}

// FinalKey es el video con música o voz, listo para el anuncio.
func FinalKey(recommendationID int64) string {
	return recKey(PrefixFinal, recommendationID, "final.mp4")
}

func recKey(prefix string, id int64, file string) string {
	return prefix + strconv.FormatInt(id, 10) + "/" + file
}

// ValidateKey acepta sólo claves dentro de las carpetas conocidas, sin
// rutas relativas ni caracteres de control.
func ValidateKey(key string) error {
	switch {
	case key == "" || len(key) > MaxKeyLength:
		return fmt.Errorf("%w: tiene que tener de 1 a %d caracteres", ErrInvalidKey, MaxKeyLength)
	case !hasKnownPrefix(key):
		return fmt.Errorf("%w: tiene que empezar con %s", ErrInvalidKey, strings.Join(prefixes, ", "))
	case strings.HasSuffix(key, "/"):
		return fmt.Errorf("%w: es una carpeta, no un archivo", ErrInvalidKey)
	}
	for part := range strings.SplitSeq(key, "/") {
		if part == "" || part == "." || part == ".." {
			return fmt.Errorf("%w: no puede tener partes vacías, . ni ..", ErrInvalidKey)
		}
	}
	for _, r := range key {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return fmt.Errorf("%w: tiene caracteres no permitidos", ErrInvalidKey)
		}
	}
	return nil
}

// ValidatePrefix acepta "" (todo el bucket) o una de las carpetas conocidas.
func ValidatePrefix(prefix string) error {
	if prefix == "" {
		return nil
	}
	for _, p := range prefixes {
		if prefix == p || prefix == strings.TrimSuffix(p, "/") {
			return nil
		}
	}
	return fmt.Errorf("%w: la carpeta tiene que ser una de %s", ErrInvalidKey, strings.Join(prefixes, ", "))
}

// NormalizePrefix agrega la barra final: "videos" → "videos/".
func NormalizePrefix(prefix string) string {
	if prefix == "" || strings.HasSuffix(prefix, "/") {
		return prefix
	}
	return prefix + "/"
}

func hasKnownPrefix(key string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(key, p) {
			return true
		}
	}
	return false
}

// Object es un archivo del bucket.
type Object struct {
	Key          string
	Size         int64 // bytes
	LastModified time.Time
	ContentType  string
}

// SizeText es el tamaño para leer: 532 B, 12,4 KB, 3,1 MB.
func SizeText(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return strconv.FormatInt(bytes, 10) + " B"
	}
	value, suffix := float64(bytes)/unit, "KB"
	for _, next := range []string{"MB", "GB"} {
		if value < unit {
			break
		}
		value, suffix = value/unit, next
	}
	return strings.Replace(strconv.FormatFloat(value, 'f', 1, 64), ".", ",", 1) + " " + suffix
}
