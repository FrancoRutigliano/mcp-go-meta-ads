package domain

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ErrInvalidTargeting: el cambio de segmentación no es válido.
var ErrInvalidTargeting = errors.New("segmentación inválida")

// TargetingDimension es la única parte de la segmentación que cambia una
// propuesta (una variable por prueba, DECISIONES.md #39).
type TargetingDimension string

const (
	DimAge              TargetingDimension = "age"
	DimGender           TargetingDimension = "gender"
	DimCountries        TargetingDimension = "countries"
	DimRegions          TargetingDimension = "regions"
	DimCities           TargetingDimension = "cities"
	DimInterests        TargetingDimension = "interests"
	DimIncludeAudiences TargetingDimension = "include_audiences"
	DimExcludeAudiences TargetingDimension = "exclude_audiences"
)

// Límites de Meta para la segmentación.
const (
	minTargetingAge  = 18
	maxTargetingAge  = 65
	minCityRadiusKm  = 17
	maxCityRadiusKm  = 80
	maxTargetingList = 50
	maxCountries     = 250
)

// Sexos que acepta la segmentación.
const (
	GenderAll    = "all"
	GenderMale   = "male"
	GenderFemale = "female"
)

// TargetingDimensions devuelve las dimensiones que se pueden cambiar.
func TargetingDimensions() []TargetingDimension {
	return []TargetingDimension{DimAge, DimGender, DimCountries, DimRegions, DimCities,
		DimInterests, DimIncludeAudiences, DimExcludeAudiences}
}

// IsLocation indica si la dimensión es una ubicación. Las tres se reemplazan
// entre sí: elegir regiones saca los países y las ciudades.
func (d TargetingDimension) IsLocation() bool {
	return d == DimCountries || d == DimRegions || d == DimCities
}

// TargetingChange es un cambio en una sola dimensión. Su forma canónica es el
// main_value de la recomendación (audience_change).
type TargetingChange struct {
	Dimension TargetingDimension
	AgeMin    int
	AgeMax    int
	Gender    string
	Values    []string // países, claves de región, ids de intereses o públicos; ordenados
	Cities    []CityRadius
}

// CityRadius es una ciudad (clave de Meta) con un radio en kilómetros.
type CityRadius struct {
	Key      string
	RadiusKm int
}

func (c CityRadius) String() string { return fmt.Sprintf("%s@%dkm", c.Key, c.RadiusKm) }

// touchesLocation indica si aplicar este cambio también reemplaza la otra
// dimensión (países, regiones y ciudades se excluyen).
func (c TargetingChange) touchesLocation(other TargetingDimension) bool {
	return c.Dimension.IsLocation() && other.IsLocation()
}

// Canonical es la forma con la que se compara lo aprobado con lo ejecutado.
func (c TargetingChange) Canonical() string {
	switch c.Dimension {
	case DimAge:
		return fmt.Sprintf("age:%d-%d", c.AgeMin, c.AgeMax)
	case DimGender:
		return "gender:" + c.Gender
	case DimCities:
		parts := make([]string, len(c.Cities))
		for i, city := range c.Cities {
			parts[i] = city.String()
		}
		return "cities:" + strings.Join(parts, ",")
	default:
		return string(c.Dimension) + ":" + strings.Join(c.Values, ",")
	}
}

var (
	countryRe = regexp.MustCompile(`^[A-Z]{2}$`)
	cityRe    = regexp.MustCompile(`^([0-9]+)@([0-9]+)(km)?$`)
)

// ParseTargetingChange lee "<dimensión>:<valor>" y lo valida. Los valores van
// separados por comas; el orden y las mayúsculas no importan.
func ParseTargetingChange(v string) (TargetingChange, error) {
	dim, value, ok := strings.Cut(strings.TrimSpace(v), ":")
	if !ok {
		return TargetingChange{}, invalidTargeting("se espera <dimensión>:<valor> (ej. age:25-45)")
	}
	c := TargetingChange{Dimension: TargetingDimension(strings.ToLower(strings.TrimSpace(dim)))}
	value = strings.TrimSpace(value)
	var err error
	switch c.Dimension {
	case DimAge:
		c.AgeMin, c.AgeMax, err = parseAgeRange(value)
	case DimGender:
		c.Gender = strings.ToLower(value)
	case DimCities:
		c.Cities, err = parseCities(value)
	case DimCountries:
		c.Values = splitList(strings.ToUpper(value))
	case DimRegions, DimInterests, DimIncludeAudiences, DimExcludeAudiences:
		c.Values = splitList(value)
	default:
		return TargetingChange{}, invalidTargeting(fmt.Sprintf("dimensión desconocida %q", dim))
	}
	if err != nil {
		return TargetingChange{}, err
	}
	return c, c.Validate()
}

func parseAgeRange(v string) (int, int, error) {
	lo, hi, ok := strings.Cut(v, "-")
	minAge, err1 := strconv.Atoi(strings.TrimSpace(lo))
	maxAge, err2 := strconv.Atoi(strings.TrimSpace(hi))
	if !ok || err1 != nil || err2 != nil {
		return 0, 0, invalidTargeting("la edad va como <desde>-<hasta> (ej. 25-45)")
	}
	return minAge, maxAge, nil
}

func parseCities(v string) ([]CityRadius, error) {
	var out []CityRadius
	for _, item := range splitList(strings.ToLower(v)) {
		m := cityRe.FindStringSubmatch(item)
		if m == nil {
			return nil, invalidTargeting("cada ciudad va como <clave>@<km> (ej. 2398834@25)")
		}
		km, _ := strconv.Atoi(m[2])
		out = append(out, CityRadius{Key: m[1], RadiusKm: km})
	}
	sortCities(out)
	return out, nil
}

// sortCities ordena por clave y radio (el orden de la forma canónica).
func sortCities(cities []CityRadius) {
	sort.Slice(cities, func(i, j int) bool {
		if cities[i].Key != cities[j].Key {
			return cities[i].Key < cities[j].Key
		}
		return cities[i].RadiusKm < cities[j].RadiusKm
	})
}

// splitList separa por comas, limpia y ordena.
func splitList(v string) []string {
	var out []string
	for item := range strings.SplitSeq(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	sort.Strings(out)
	return out
}

// Validate verifica límites y formatos.
func (c TargetingChange) Validate() error {
	switch c.Dimension {
	case DimAge:
		if c.AgeMin < minTargetingAge || c.AgeMax > maxTargetingAge || c.AgeMin > c.AgeMax {
			return invalidTargeting(fmt.Sprintf("la edad va de %d a %d", minTargetingAge, maxTargetingAge))
		}
		return nil
	case DimGender:
		if c.Gender != GenderAll && c.Gender != GenderMale && c.Gender != GenderFemale {
			return invalidTargeting("el sexo es all, male o female")
		}
		return nil
	case DimCities:
		return validateCities(c.Cities)
	case DimCountries:
		return validateList(c.Values, false, maxCountries, func(s string) bool { return countryRe.MatchString(s) }, "países en 2 letras")
	case DimRegions:
		return validateList(c.Values, false, maxTargetingList, ValidMetaID, "claves de región numéricas")
	case DimInterests, DimIncludeAudiences, DimExcludeAudiences:
		return validateList(c.Values, true, maxTargetingList, ValidMetaID, "ids numéricos")
	}
	return invalidTargeting(fmt.Sprintf("dimensión desconocida %q", c.Dimension))
}

func validateCities(cities []CityRadius) error {
	if len(cities) == 0 || len(cities) > maxTargetingList {
		return invalidTargeting(fmt.Sprintf("van entre 1 y %d ciudades", maxTargetingList))
	}
	seen := make(map[string]bool, len(cities))
	for _, city := range cities {
		if !ValidMetaID(city.Key) || city.RadiusKm < minCityRadiusKm || city.RadiusKm > maxCityRadiusKm {
			return invalidTargeting(fmt.Sprintf("el radio de una ciudad va de %d a %d km", minCityRadiusKm, maxCityRadiusKm))
		}
		if seen[city.Key] {
			return invalidTargeting("una ciudad está repetida")
		}
		seen[city.Key] = true
	}
	return nil
}

func validateList(values []string, emptyOK bool, limit int, valid func(string) bool, what string) error {
	if (!emptyOK && len(values) == 0) || len(values) > limit {
		return invalidTargeting(fmt.Sprintf("hacen falta entre 1 y %d %s", limit, what))
	}
	seen := make(map[string]bool, len(values))
	for _, v := range values {
		if !valid(v) {
			return invalidTargeting(fmt.Sprintf("%q no es válido: van %s", v, what))
		}
		if seen[v] {
			return invalidTargeting(fmt.Sprintf("%q está repetido", v))
		}
		seen[v] = true
	}
	return nil
}

// TargetingError dice qué está mal en un cambio de segmentación; errors.Is lo
// reconoce como ErrInvalidTargeting.
type TargetingError struct{ Reason string }

func (e *TargetingError) Error() string        { return ErrInvalidTargeting.Error() + ": " + e.Reason }
func (e *TargetingError) Is(target error) bool { return target == ErrInvalidTargeting }

func invalidTargeting(msg string) error { return &TargetingError{Reason: msg} }
