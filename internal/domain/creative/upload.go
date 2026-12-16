package creative

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
)

// UploadFolder es dónde deja Franco un archivo que sube desde la página
// /subir (DECISIONES.md #53).
type UploadFolder string

const (
	// UploadAds: fotos y videos propios para propose_new_ad (uploads/).
	UploadAds UploadFolder = "ads"
	// UploadMusic: temas sin derechos para mix_creative_audio (music/).
	UploadMusic UploadFolder = "music"

	maxImageBytes int64 = 30 << 20
	// maxVideoBytes es el mismo tope que acepta la mezcla de sonido.
	maxVideoBytes int64 = 200 << 20
	maxAudioBytes int64 = 50 << 20
	// MaxUploadRequestBytes es lo máximo que se lee de un envío de la página.
	MaxUploadRequestBytes = maxVideoBytes + 1<<20

	maxUploadBaseName = 80
	uploadStampLayout = "20060102-150405"
)

// ErrInvalidUpload: el archivo no se puede subir a esa carpeta.
var ErrInvalidUpload = errors.New("archivo no permitido")

// uploadKind es lo que se acepta de cada extensión: el tipo que se guarda,
// el tope, los tipos que puede detectar net/http en los primeros bytes y, si
// net/http no lo reconoce, una prueba propia sobre esos bytes.
type uploadKind struct {
	contentType string
	max         int64
	sniffed     []string
	magic       func(head []byte) bool
}

var uploadKinds = map[UploadFolder]map[string]uploadKind{
	UploadAds: {
		".jpg":  {"image/jpeg", maxImageBytes, []string{"image/jpeg"}, nil},
		".jpeg": {"image/jpeg", maxImageBytes, []string{"image/jpeg"}, nil},
		".png":  {"image/png", maxImageBytes, []string{"image/png"}, nil},
		// net/http no reconoce la marca QuickTime: un .mov, o un .MP4 que
		// exporta el iPhone con marca "qt  ", se reconoce por su primera caja
		// (ftyp, moov, wide, mdat o free). Meta acepta los dos formatos.
		".mp4": {"video/mp4", maxVideoBytes, []string{"video/mp4"}, isQuickTime},
		".mov": {"video/quicktime", maxVideoBytes, []string{"video/mp4"}, isQuickTime},
	},
	UploadMusic: {
		// Un mp3 sin etiqueta ID3 empieza directo con un cuadro MPEG.
		".mp3": {"audio/mpeg", maxAudioBytes, []string{"audio/mpeg"}, isMPEGFrame},
		".m4a": {"audio/mp4", maxAudioBytes, []string{"audio/mp4", "video/mp4"}, nil},
		".wav": {"audio/wav", maxAudioBytes, []string{"audio/wave"}, nil},
	},
}

var uploadPrefixes = map[UploadFolder]string{UploadAds: PrefixUploads, UploadMusic: PrefixMusic}

// ParseUploadFolder acepta "ads" o "music".
func ParseUploadFolder(s string) (UploadFolder, error) {
	f := UploadFolder(strings.ToLower(strings.TrimSpace(s)))
	if _, ok := uploadKinds[f]; !ok {
		return "", fmt.Errorf("%w: la carpeta tiene que ser %s o %s", ErrInvalidUpload, UploadAds, UploadMusic)
	}
	return f, nil
}

// UploadKey arma la clave del bucket: carpeta, fecha y hora argentina y el
// nombre limpio. Rechaza extensiones que no van en esa carpeta.
func UploadKey(folder UploadFolder, filename string, at time.Time) (string, error) {
	kinds, ok := uploadKinds[folder]
	if !ok {
		return "", fmt.Errorf("%w: carpeta desconocida %q", ErrInvalidUpload, folder)
	}
	base := baseName(filename)
	ext := strings.ToLower(path.Ext(base))
	if _, ok := kinds[ext]; !ok {
		return "", fmt.Errorf("%w: en esta carpeta van %s", ErrInvalidUpload, extList(kinds))
	}
	stem := slug(strings.TrimSuffix(base, path.Ext(base)))
	key := uploadPrefixes[folder] + at.In(argentina).Format(uploadStampLayout) + "-" + stem + ext
	if err := ValidateKey(key); err != nil {
		return "", err
	}
	return key, nil
}

// CheckUploadContent compara la extensión de la clave con los primeros bytes:
// lo que detectó http.DetectContentType (sniffed) y, si hace falta, los bytes
// mismos (head). Devuelve el tipo a guardar.
func CheckUploadContent(key, sniffed string, head []byte) (string, error) {
	kind, ok := kindOf(key)
	if !ok {
		return "", fmt.Errorf("%w: extensión desconocida", ErrInvalidUpload)
	}
	got, _, _ := strings.Cut(sniffed, ";")
	for _, want := range kind.sniffed {
		if strings.TrimSpace(got) == want {
			return kind.contentType, nil
		}
	}
	if kind.magic != nil && kind.magic(head) {
		return kind.contentType, nil
	}
	return "", fmt.Errorf("%w: el contenido no es un %s de verdad", ErrInvalidUpload, path.Ext(key))
}

// isQuickTime mira la primera caja: 4 bytes de largo y 4 de tipo.
func isQuickTime(head []byte) bool {
	if len(head) < 8 {
		return false
	}
	switch string(head[4:8]) {
	case "ftyp", "moov", "wide", "mdat", "free":
		return true
	}
	return false
}

// isMPEGFrame es la sincronización de un cuadro MPEG de audio (11 bits en 1).
func isMPEGFrame(head []byte) bool {
	return len(head) >= 2 && head[0] == 0xFF && head[1]&0xE0 == 0xE0
}

// MaxUploadBytes es el tope del archivo según su extensión (0 si no se acepta).
func MaxUploadBytes(key string) int64 {
	kind, _ := kindOf(key)
	return kind.max
}

// TooLargeForUpload dice si un envío de declared bytes no puede entrar en la
// clave, contando un margen para el resto del formulario. Sirve para avisar
// antes de gastar el código; el tope real se mide al leer el archivo.
func TooLargeForUpload(key string, declared int64) bool {
	const formOverhead = 64 << 10
	return declared > 0 && declared > MaxUploadBytes(key)+formOverhead
}

// UploadLimitsText resume los topes para la página.
func UploadLimitsText() string {
	return fmt.Sprintf("fotos hasta %s, videos hasta %s, música hasta %s",
		SizeText(maxImageBytes), SizeText(maxVideoBytes), SizeText(maxAudioBytes))
}

func kindOf(key string) (uploadKind, bool) {
	for folder, prefix := range uploadPrefixes {
		if strings.HasPrefix(key, prefix) {
			k, ok := uploadKinds[folder][strings.ToLower(path.Ext(key))]
			return k, ok
		}
	}
	return uploadKind{}, false
}

// baseName se queda con el nombre sin carpetas, venga con / o con \.
func baseName(name string) string {
	name = strings.ReplaceAll(strings.TrimSpace(name), `\`, "/")
	return path.Base(name)
}

var accents = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n")

// slug deja minúsculas, números y guiones; si no queda nada, "archivo".
func slug(s string) string {
	s = accents.Replace(strings.ToLower(s))
	var b strings.Builder
	dash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.TrimRight(b.String(), "-")
	if len(out) > maxUploadBaseName {
		out = strings.TrimRight(out[:maxUploadBaseName], "-")
	}
	if out == "" {
		return "archivo"
	}
	return out
}

func extList(kinds map[string]uploadKind) string {
	order := []string{".jpg", ".jpeg", ".png", ".mp4", ".mov", ".mp3", ".m4a", ".wav"}
	var out []string
	for _, e := range order {
		if _, ok := kinds[e]; ok {
			out = append(out, e)
		}
	}
	return strings.Join(out, ", ")
}

// argentina es la hora de Franco (UTC−3, sin horario de verano).
var argentina = time.FixedZone("ART", -3*60*60)
