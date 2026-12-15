package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Límites de Meta para el texto principal y el título de un anuncio.
const (
	maxPrimaryText = 2200
	maxHeadline    = 255
)

var (
	// ErrInvalidCopyChange: el texto pedido no es válido (vacío o muy largo).
	ErrInvalidCopyChange = errors.New("el cambio de texto no es válido")
	// ErrCopyNotEditable: el texto del anuncio es el de una publicación de la
	// página o de Instagram, que no se puede cambiar desde el anuncio.
	ErrCopyNotEditable = errors.New("el texto del anuncio es el de una publicación y no se cambia desde el anuncio")
	// ErrCopyUnchanged: el anuncio ya tiene ese texto como único texto.
	ErrCopyUnchanged = errors.New("el anuncio ya tiene ese texto")
	// ErrCopyDrifted: el creativo del anuncio cambió desde que se armó la propuesta.
	ErrCopyDrifted = errors.New("el creativo del anuncio cambió desde que se armó la propuesta")
)

// CopyChange es el texto nuevo de un anuncio: el principal, el título o los
// dos. Lo que queda vacío no se toca. Es una sola variable: copy.
type CopyChange struct {
	PrimaryText string `json:"primary_text,omitempty"`
	Headline    string `json:"headline,omitempty"`
}

// Normalize saca espacios de los bordes y unifica los saltos de línea, para que
// el mismo texto dé siempre el mismo main_value.
func (c CopyChange) Normalize() CopyChange {
	clean := func(s string) string {
		return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	}
	return CopyChange{PrimaryText: clean(c.PrimaryText), Headline: clean(c.Headline)}
}

// Validate pide al menos un texto y respeta los largos de Meta.
func (c CopyChange) Validate() error {
	switch {
	case c.PrimaryText == "" && c.Headline == "":
		return fmt.Errorf("%w: falta el texto principal o el título", ErrInvalidCopyChange)
	case utf8.RuneCountInString(c.PrimaryText) > maxPrimaryText:
		return fmt.Errorf("%w: el texto principal pasa de %d caracteres", ErrInvalidCopyChange, maxPrimaryText)
	case utf8.RuneCountInString(c.Headline) > maxHeadline:
		return fmt.Errorf("%w: el título pasa de %d caracteres", ErrInvalidCopyChange, maxHeadline)
	}
	return nil
}

// MainValue es el valor que se aprueba: un JSON con los textos nuevos, en
// orden fijo, ej. {"primary_text":"...","headline":"..."}.
func (c CopyChange) MainValue() string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(c); err != nil {
		return ""
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// ParseCopyChange lee un main_value de copy_change y lo deja normalizado.
func ParseCopyChange(v string) (CopyChange, error) {
	dec := json.NewDecoder(strings.NewReader(v))
	dec.DisallowUnknownFields()
	var c CopyChange
	if err := dec.Decode(&c); err != nil {
		return CopyChange{}, fmt.Errorf("%w: main_value tiene que ser el JSON que devuelve propose_copy_change, ej. {\"primary_text\":\"...\"}", ErrInvalidCopyChange)
	}
	c = c.Normalize()
	if err := c.Validate(); err != nil {
		return CopyChange{}, err
	}
	return c, nil
}

// AdCopy es el texto actual de un anuncio, leído de su creativo.
type AdCopy struct {
	Ad         Ad
	CreativeID string
	// PrimaryTexts y Headlines son las variantes del creativo (una sola si no
	// usa variantes).
	PrimaryTexts []string
	Headlines    []string
	// TextEditable es falso si el texto sale de una publicación de la página o
	// de Instagram: ese texto no se cambia desde el anuncio.
	TextEditable bool
}

// CopyDraft es el cambio de texto a aplicar y el creativo sobre el que se armó.
type CopyDraft struct {
	Change     CopyChange
	CreativeID string
	Before     AdCopy
}
