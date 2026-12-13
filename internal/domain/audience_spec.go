package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ErrInvalidAudience: la especificación del público no es válida.
var ErrInvalidAudience = errors.New("público inválido")

// AudienceKind es qué tipo de público se crea.
type AudienceKind string

const (
	AudienceVisitors   AudienceKind = "visitors"    // visitaron el sitio (PageView)
	AudienceAddToCart  AudienceKind = "add_to_cart" // agregaron al carrito
	AudienceCheckout   AudienceKind = "checkout"    // iniciaron el pago
	AudiencePurchasers AudienceKind = "purchasers"  // compraron
	AudienceIGEngaged  AudienceKind = "ig_engaged"  // interactuaron con la cuenta de Instagram
	// AudienceIGFollowers: siguen la cuenta de Instagram. No lleva días: es
	// quien sigue hoy.
	AudienceIGFollowers AudienceKind = "ig_followers"
	AudienceLookalike   AudienceKind = "lookalike" // similar a otro público
)

// AudienceSource es de dónde sale la gente del público.
type AudienceSource string

const (
	SourcePixel     AudienceSource = "pixel"
	SourceInstagram AudienceSource = "instagram"
	SourceAudience  AudienceSource = "audience" // otro público (similares)
)

// Límites de Meta para cada fuente (DECISIONES.md #38).
const (
	maxPixelRetentionDays     = 180
	maxInstagramRetentionDays = 365
	minLookalikePercent       = 1
	maxLookalikePercent       = 10
)

type kindInfo struct {
	source     AudienceSource
	pixelEvent string
	label      string
	maxDays    int
}

var audienceKinds = map[AudienceKind]kindInfo{
	AudienceVisitors:    {SourcePixel, "PageView", "Visitaron el sitio", maxPixelRetentionDays},
	AudienceAddToCart:   {SourcePixel, "AddToCart", "Agregaron al carrito", maxPixelRetentionDays},
	AudienceCheckout:    {SourcePixel, "InitiateCheckout", "Iniciaron el pago", maxPixelRetentionDays},
	AudiencePurchasers:  {SourcePixel, "Purchase", "Compraron", maxPixelRetentionDays},
	AudienceIGEngaged:   {SourceInstagram, "", "Interactuaron en Instagram", maxInstagramRetentionDays},
	AudienceIGFollowers: {SourceInstagram, "", "Seguidores de Instagram", 0},
	AudienceLookalike:   {SourceAudience, "", "Similar", 0},
}

// AudienceKinds devuelve los tipos de público que se pueden crear.
func AudienceKinds() []AudienceKind {
	return []AudienceKind{AudienceVisitors, AudienceAddToCart, AudienceCheckout,
		AudiencePurchasers, AudienceIGEngaged, AudienceIGFollowers, AudienceLookalike}
}

// PixelEvent es el evento del píxel que define el público; vacío si no sale
// del píxel.
func (k AudienceKind) PixelEvent() string { return audienceKinds[k].pixelEvent }

// AudienceSpec describe un público a crear. Su forma canónica es el
// main_value de la recomendación: lo que se aprueba es exactamente lo que se
// crea.
type AudienceSpec struct {
	Kind     AudienceKind
	Days     int    // retención, para los que no son similares
	OriginID string // similares: público de origen
	Country  string // similares: país, código de 2 letras
	Percent  int    // similares: 1 a 10
}

// Source es de dónde sale la gente del público.
func (s AudienceSpec) Source() AudienceSource { return audienceKinds[s.Kind].source }

// Validate verifica tipo y límites.
func (s AudienceSpec) Validate() error {
	info, ok := audienceKinds[s.Kind]
	switch {
	case !ok:
		return fmt.Errorf("%w: tipo desconocido %q", ErrInvalidAudience, s.Kind)
	case s.Kind == AudienceLookalike:
		return s.validateLookalike()
	case s.Kind == AudienceIGFollowers:
		if s.Days != 0 {
			return fmt.Errorf("%w: los seguidores no llevan días", ErrInvalidAudience)
		}
		return nil
	case s.Days < 1 || s.Days > info.maxDays:
		return fmt.Errorf("%w: los días tienen que ir de 1 a %d", ErrInvalidAudience, info.maxDays)
	}
	return nil
}

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

func (s AudienceSpec) validateLookalike() error {
	switch {
	case !ValidMetaID(s.OriginID):
		return fmt.Errorf("%w: el público de origen tiene que ser un id de Meta", ErrInvalidAudience)
	case !countryCode.MatchString(s.Country):
		return fmt.Errorf("%w: el país va en 2 letras (ej. AR)", ErrInvalidAudience)
	case s.Percent < minLookalikePercent || s.Percent > maxLookalikePercent:
		return fmt.Errorf("%w: el porcentaje va de %d a %d", ErrInvalidAudience, minLookalikePercent, maxLookalikePercent)
	}
	return nil
}

// Canonical es la forma con la que se compara la recomendación aprobada con lo
// que se crea: "add_to_cart:30d" o "lookalike:<origen>:AR:1%".
func (s AudienceSpec) Canonical() string {
	switch s.Kind {
	case AudienceLookalike:
		return fmt.Sprintf("lookalike:%s:%s:%d%%", s.OriginID, s.Country, s.Percent)
	case AudienceIGFollowers:
		return string(s.Kind)
	}
	return fmt.Sprintf("%s:%dd", s.Kind, s.Days)
}

// DefaultName es el nombre con el que se crea en Meta. originName es el nombre
// del público de origen (sólo similares).
func (s AudienceSpec) DefaultName(originName string) string {
	if s.Kind == AudienceLookalike {
		return fmt.Sprintf("MCP · Similar %d%% %s · %s", s.Percent, s.Country, originName)
	}
	if s.Kind == AudienceIGFollowers {
		return "MCP · " + audienceKinds[s.Kind].label
	}
	return fmt.Sprintf("MCP · %s · %d días", audienceKinds[s.Kind].label, s.Days)
}

// ParseAudienceSpec lee la forma canónica (sin importar mayúsculas ni
// espacios) y la valida.
func ParseAudienceSpec(v string) (AudienceSpec, error) {
	parts := strings.Split(strings.TrimSpace(v), ":")
	kind := AudienceKind(strings.ToLower(parts[0]))
	var s AudienceSpec
	var err error
	switch {
	case kind == AudienceLookalike:
		s, err = parseLookalike(parts)
	case kind == AudienceIGFollowers && len(parts) == 1:
		s = AudienceSpec{Kind: kind}
	default:
		s, err = parseRetention(kind, parts)
	}
	if err != nil {
		return AudienceSpec{}, err
	}
	return s, s.Validate()
}

func parseRetention(kind AudienceKind, parts []string) (AudienceSpec, error) {
	if len(parts) != 2 || !strings.HasSuffix(strings.ToLower(parts[1]), "d") {
		return AudienceSpec{}, fmt.Errorf("%w: se espera <tipo>:<días>d (ej. add_to_cart:30d)", ErrInvalidAudience)
	}
	days, err := strconv.Atoi(strings.TrimSuffix(strings.ToLower(parts[1]), "d"))
	if err != nil {
		return AudienceSpec{}, fmt.Errorf("%w: días inválidos %q", ErrInvalidAudience, parts[1])
	}
	return AudienceSpec{Kind: kind, Days: days}, nil
}

func parseLookalike(parts []string) (AudienceSpec, error) {
	if len(parts) != 4 || !strings.HasSuffix(parts[3], "%") {
		return AudienceSpec{}, fmt.Errorf("%w: se espera lookalike:<id de origen>:<país>:<1-10>%%", ErrInvalidAudience)
	}
	pct, err := strconv.Atoi(strings.TrimSuffix(parts[3], "%"))
	if err != nil {
		return AudienceSpec{}, fmt.Errorf("%w: porcentaje inválido %q", ErrInvalidAudience, parts[3])
	}
	return AudienceSpec{Kind: AudienceLookalike, OriginID: parts[1],
		Country: strings.ToUpper(parts[2]), Percent: pct}, nil
}
