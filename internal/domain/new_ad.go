package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MediaFromStore indica que la foto del anuncio es la del producto en
// Tiendanube, no un archivo del bucket.
const MediaFromStore = "tiendanube"

// DefaultCTA es el botón por defecto de un anuncio de ventas.
const DefaultCTA = "SHOP_NOW"

// ctas son los botones que acepta propose_new_ad: los de compra de Meta.
var ctas = []string{"SHOP_NOW", "BUY_NOW", "ORDER_NOW", "LEARN_MORE", "GET_OFFER", "SEE_MORE"}

var (
	// ErrInvalidNewAd: el pedido del anuncio nuevo no es válido.
	ErrInvalidNewAd = errors.New("el anuncio nuevo no es válido")
	// ErrProductNotSellable: el producto no está publicado o no tiene stock.
	ErrProductNotSellable = errors.New("el producto no está publicado o no tiene stock: no se promociona")
	// ErrNoProductImage: se pidió la foto del producto y Tiendanube no tiene.
	ErrNoProductImage = errors.New("el producto no tiene foto en Tiendanube: pasá un archivo del bucket")
	// ErrVideoNotReady: Meta no terminó de procesar el video a tiempo.
	ErrVideoNotReady = errors.New("meta no terminó de procesar el video")
)

// MediaKind es si el creativo es una imagen o un video.
type MediaKind string

const (
	MediaImage MediaKind = "image"
	MediaVideo MediaKind = "video"
)

// MediaKindOf deduce el tipo por la extensión de la clave del bucket.
func MediaKindOf(key string) (MediaKind, error) {
	switch strings.ToLower(path.Ext(key)) {
	case ".jpg", ".jpeg", ".png":
		return MediaImage, nil
	case ".mp4", ".mov":
		return MediaVideo, nil
	}
	return "", fmt.Errorf("%w: el archivo tiene que ser .jpg, .png, .mp4 o .mov", ErrInvalidNewAd)
}

// NewAdRequest es el anuncio a crear en un conjunto. Es una sola variable:
// creative. El anuncio nace pausado.
type NewAdRequest struct {
	AdSetID     string `json:"adset_id"`
	ProductID   int64  `json:"product_id"`
	Media       string `json:"media"` // clave del bucket o "tiendanube"
	PrimaryText string `json:"primary_text"`
	Headline    string `json:"headline"`
	CTA         string `json:"cta"`
	Link        string `json:"link"`
}

// Normalize limpia espacios, pone los valores por defecto que no dependen de
// la tienda y unifica los saltos de línea, para que el mismo anuncio dé
// siempre el mismo main_value.
func (r NewAdRequest) Normalize() NewAdRequest {
	clean := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }
	r.AdSetID, r.Media, r.Link = strings.TrimSpace(r.AdSetID), strings.TrimSpace(r.Media), strings.TrimSpace(r.Link)
	r.PrimaryText, r.Headline = clean(r.PrimaryText), clean(r.Headline)
	r.CTA = strings.ToUpper(strings.TrimSpace(r.CTA))
	if r.CTA == "" {
		r.CTA = DefaultCTA
	}
	if r.Media == "" {
		r.Media = MediaFromStore
	}
	return r
}

// Validate revisa lo que no depende de Meta ni de la tienda. Link puede venir
// vacío: se completa con el link del producto.
func (r NewAdRequest) Validate() error {
	switch {
	case !ValidMetaID(r.AdSetID):
		return fmt.Errorf("%w: el id del conjunto tiene que ser un número de Meta", ErrInvalidNewAd)
	case r.ProductID <= 0:
		return fmt.Errorf("%w: falta el id del producto de Tiendanube (para chequear el stock)", ErrInvalidNewAd)
	case r.PrimaryText == "" || utf8.RuneCountInString(r.PrimaryText) > maxPrimaryText:
		return fmt.Errorf("%w: el texto principal va de 1 a %d caracteres", ErrInvalidNewAd, maxPrimaryText)
	case r.Headline == "" || utf8.RuneCountInString(r.Headline) > maxHeadline:
		return fmt.Errorf("%w: el título va de 1 a %d caracteres", ErrInvalidNewAd, maxHeadline)
	case !slices.Contains(ctas, r.CTA):
		return fmt.Errorf("%w: el botón tiene que ser uno de %s", ErrInvalidNewAd, strings.Join(ctas, ", "))
	}
	if r.Link != "" {
		if err := validLink(r.Link); err != nil {
			return err
		}
	}
	if r.Media != MediaFromStore {
		if _, err := MediaKindOf(r.Media); err != nil {
			return err
		}
	}
	return nil
}

func validLink(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("%w: el link tiene que ser una URL https de la tienda", ErrInvalidNewAd)
	}
	return nil
}

// MainValue es el valor que se aprueba: el JSON del anuncio entero, en orden
// fijo. Cambiar el texto, el archivo, el botón o el link es otro anuncio.
func (r NewAdRequest) MainValue() string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r); err != nil {
		return ""
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// ParseNewAdRequest lee un main_value de new_ad y lo deja normalizado.
func ParseNewAdRequest(v string) (NewAdRequest, error) {
	dec := json.NewDecoder(strings.NewReader(v))
	dec.DisallowUnknownFields()
	var r NewAdRequest
	if err := dec.Decode(&r); err != nil {
		return NewAdRequest{}, fmt.Errorf("%w: main_value tiene que ser el JSON que devuelve propose_new_ad", ErrInvalidNewAd)
	}
	r = r.Normalize()
	if err := r.Validate(); err != nil {
		return NewAdRequest{}, err
	}
	if r.Link == "" {
		return NewAdRequest{}, fmt.Errorf("%w: falta el link", ErrInvalidNewAd)
	}
	return r, nil
}

// NewAdDraft es el anuncio a crear al confirmar, con lo que se leyó al proponer.
type NewAdDraft struct {
	Request     NewAdRequest // ya con el link completo: es lo que se aprueba
	Kind        MediaKind
	ProductName string
	// ProductImageURL es la foto del producto: la imagen del anuncio si Media
	// es "tiendanube", o la miniatura si es un video.
	ProductImageURL string
	AdSetName       string
	CampaignID      string
}

// AdName es el nombre del anuncio en Meta.
func (d NewAdDraft) AdName() string {
	return d.ProductName + " · " + string(d.Kind) + " · MCP " + strconv.FormatInt(d.Request.ProductID, 10)
}

// NewAd es lo que se manda a Meta para crear el creativo y el anuncio.
type NewAd struct {
	AdSetID         string
	Name            string
	PageID          string
	InstagramUserID string
	PrimaryText     string
	Headline        string
	CTA             string
	Link            string
	ImageHash       string // la imagen, o la miniatura del video
	VideoID         string // vacío para un anuncio de imagen
}
