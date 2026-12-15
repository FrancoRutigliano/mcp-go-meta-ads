// Package httpimage baja una imagen pública por https: la foto de un producto
// de Tiendanube, para subirla a Meta como imagen de un anuncio.
package httpimage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

var (
	// ErrNotHTTPS: sólo se bajan imágenes por https.
	ErrNotHTTPS = errors.New("la imagen tiene que ser una URL https")
	// ErrNotImage: lo que se bajó no es una imagen.
	ErrNotImage = errors.New("lo que se bajó no es una imagen")
	// ErrTooLarge: la imagen supera el máximo.
	ErrTooLarge = errors.New("la imagen supera el máximo")
)

// Fetcher baja imágenes con un cliente HTTP con timeout.
type Fetcher struct{ http *http.Client }

// New construye el Fetcher. client tiene que traer su timeout.
func New(client *http.Client) *Fetcher { return &Fetcher{http: client} }

// Fetch baja la imagen de rawURL, de hasta maxBytes.
func (f *Fetcher) Fetch(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error) {
	const op = "httpimage.Fetch"
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, domain.NewError(domain.KindInvalidInput, op, ErrNotHTTPS)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, domain.NewError(domain.KindInvalidInput, op, err)
	}
	resp, err := f.http.Do(req)
	if err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("no se pudo bajar la imagen: %w", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("la imagen respondió %d", resp.StatusCode))
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
		return nil, domain.NewError(domain.KindInvalidInput, op, ErrNotImage)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, domain.NewError(domain.KindUpstream, op, fmt.Errorf("no se pudo leer la imagen: %w", err))
	}
	if int64(len(data)) > maxBytes {
		return nil, domain.NewError(domain.KindInvalidInput, op, ErrTooLarge)
	}
	return data, nil
}
