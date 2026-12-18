package mailcampaign

import (
	"crypto/sha256"
	"encoding/hex"
	"mime"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

// La imagen principal de una versión (pedido de Franco del 18/12): una foto
// propia de uploads/ (por ejemplo hecha en Canva y subida con /subir), que
// ocupa el ancho del mail y lleva al mismo link que el botón.

const (
	// MaxImageBytes es lo más que pesa la imagen: más pesada tarda en
	// abrir en el celular y algunos clientes la cortan.
	MaxImageBytes = 3 << 20
	// maxImageAltRunes es el largo de la descripción, que se lee cuando el
	// cliente de mail no muestra imágenes.
	maxImageAltRunes = 120
	// imageTokenLen es el largo de la marca de la imagen en su link público.
	imageTokenLen = 12
)

// imageTypes son los formatos que se ven en todos los clientes de mail
// (webp no se ve en Outlook).
var imageTypes = map[string]string{".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif"}

// HasImage dice si la versión lleva imagen principal.
func (v Version) HasImage() bool { return v.ImageKey != "" }

func checkImage(v Version) error {
	if !v.HasImage() {
		if v.ImageAlt != "" {
			return invalid("image_alt va sólo con image_key")
		}
		return nil
	}
	if err := creative.ValidateKey(v.ImageKey); err != nil || !strings.HasPrefix(v.ImageKey, creative.PrefixUploads) {
		return invalid("image_key tiene que ser un archivo de %s (subido con /subir)", creative.PrefixUploads)
	}
	if _, ok := imageTypes[strings.ToLower(path.Ext(v.ImageKey))]; !ok {
		return invalid("la imagen tiene que ser .jpg, .png o .gif")
	}
	switch {
	case v.ImageAlt == "" || utf8.RuneCountInString(v.ImageAlt) > maxImageAltRunes || strings.ContainsAny(v.ImageAlt, "\r\n"):
		return invalid("image_alt describe la imagen en una línea, de 1 a %d caracteres", maxImageAltRunes)
	case strings.ContainsAny(v.ImageAlt, "{}"):
		return invalid("image_alt no lleva reemplazos")
	}
	return nil
}

// CheckImageObject revisa el archivo del bucket: una imagen que se ve en
// todos los clientes de mail y que no pesa de más.
func CheckImageObject(key, contentType string, size int64) error {
	media, _, err := mime.ParseMediaType(contentType)
	allowed := make([]string, 0, len(imageTypes))
	for _, t := range imageTypes {
		allowed = append(allowed, t)
	}
	switch {
	case err != nil || !slices.Contains(allowed, media):
		return invalid("%s no es una imagen .jpg, .png o .gif", key)
	case size <= 0:
		return invalid("%s está vacía", key)
	case size > MaxImageBytes:
		return invalid("%s pesa más de %d MB: exportala más liviana (JPG) y subila de nuevo", key, MaxImageBytes>>20)
	}
	return nil
}

// ImageToken marca la imagen en su link público: cambia si cambia la
// imagen, así la huella de la prueba también cambia.
func ImageToken(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])[:imageTokenLen]
}
