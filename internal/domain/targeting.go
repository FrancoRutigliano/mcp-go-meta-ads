package domain

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	kmPerMile = 1.609344
	// Códigos de sexo de Meta.
	metaMale   = 1
	metaFemale = 2
)

// Targeting es la segmentación de un conjunto tal como la devuelve Meta. Se
// guarda entera porque Meta la reemplaza completa al cambiarla: lo que el MCP
// no conoce (plataformas, Advantage+, ubicaciones con radio) tiene que volver
// igual (DECISIONES.md #39). Es inmutable: Apply devuelve una copia.
type Targeting struct{ raw map[string]any }

// NewTargeting copia la segmentación recibida.
func NewTargeting(raw map[string]any) Targeting { return Targeting{raw: deepCopy(raw)} }

// Raw devuelve una copia para mandar a Meta.
func (t Targeting) Raw() map[string]any { return deepCopy(t.raw) }

// deepCopy copia mapas y listas sin pasar por JSON, así los números que vienen
// como json.Number (ids largos) vuelven exactos.
func deepCopy(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = copyValue(v)
	}
	return out
}

func copyValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return deepCopy(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = copyValue(item)
		}
		return out
	}
	return v
}

// HasLocation indica si la segmentación tiene ubicación. Meta siempre la
// pide: sin ella, lo leído está incompleto y no se reescribe.
func (t Targeting) HasLocation() bool {
	geo, _ := t.raw["geo_locations"].(map[string]any)
	return len(geo) > 0
}

// AdvantageAudience indica si Meta puede ampliar el público (Advantage+
// audiencia): la edad y el sexo pasan a ser sugerencias.
func (t Targeting) AdvantageAudience() bool {
	auto, _ := t.raw["targeting_automation"].(map[string]any)
	return number(auto["advantage_audience"]) == 1
}

// IsSuggestionUnder indica si, con esa segmentación, el cambio es una
// sugerencia para Meta y no un límite: con Advantage+ audiencia la edad, el
// sexo, los intereses y los públicos incluidos son sugerencias; la ubicación
// y las exclusiones siguen siendo límites.
func (c TargetingChange) IsSuggestionUnder(t Targeting) bool {
	switch c.Dimension {
	case DimAge, DimGender, DimInterests, DimIncludeAudiences:
		return t.AdvantageAudience()
	}
	return false
}

// knownGeoKeys son las claves de geo_locations que el MCP sabe cambiar.
var knownGeoKeys = map[string]bool{"countries": true, "regions": true, "cities": true, "location_types": true}

// OtherLocations describe las ubicaciones que el MCP no edita (radio
// alrededor de un punto, códigos postales, etc.). Cambiar la ubicación las
// reemplaza, así que la propuesta tiene que avisarlo.
func (t Targeting) OtherLocations() []string {
	geo, _ := t.raw["geo_locations"].(map[string]any)
	var out []string
	for key, v := range geo {
		if knownGeoKeys[key] {
			continue
		}
		items, _ := v.([]any)
		if key != "custom_locations" {
			out = append(out, fmt.Sprintf("%s (%d)", key, len(items)))
			continue
		}
		for _, it := range items {
			out = append(out, customLocationLabel(it))
		}
	}
	sort.Strings(out)
	return out
}

func customLocationLabel(v any) string {
	loc, _ := v.(map[string]any)
	name := str(loc["name"])
	if name == "" {
		name = fmt.Sprintf("%.4f,%.4f", number(loc["latitude"]), number(loc["longitude"]))
	}
	unit := "km"
	if loc["distance_unit"] == "mile" {
		unit = "millas"
	}
	return fmt.Sprintf("%s a %.0f %s", name, number(loc["radius"]), unit)
}

// LocationsReplacedBy lista lo que hoy tiene la ubicación y el cambio borra:
// las otras dimensiones de ubicación y las que el MCP no edita.
func (t Targeting) LocationsReplacedBy(c TargetingChange) []string {
	if !c.Dimension.IsLocation() {
		return nil
	}
	var out []string
	for _, dim := range []TargetingDimension{DimCountries, DimRegions, DimCities} {
		if dim != c.Dimension && len(t.Items(dim)) > 0 {
			out = append(out, t.Current(dim))
		}
	}
	return append(out, t.OtherLocations()...)
}

// LocationFingerprint resume toda la ubicación (lo que el MCP edita y lo que
// no), para detectar si cambió entre la propuesta y la confirmación.
func (t Targeting) LocationFingerprint() string {
	parts := []string{t.Current(DimCountries), t.Current(DimRegions), t.Current(DimCities)}
	return strings.Join(append(parts, t.OtherLocations()...), "|")
}

// Current es el valor actual de una dimensión, en la misma forma canónica que
// TargetingChange.Canonical.
func (t Targeting) Current(dim TargetingDimension) string {
	geo, _ := t.raw["geo_locations"].(map[string]any)
	switch dim {
	case DimAge:
		lo, hi := t.ageRange()
		return fmt.Sprintf("age:%d-%d", lo, hi)
	case DimGender:
		return "gender:" + t.gender()
	case DimCountries:
		return "countries:" + strings.Join(sortedStrings(geo["countries"], ""), ",")
	case DimRegions:
		return "regions:" + strings.Join(sortedStrings(geo["regions"], "key"), ",")
	case DimCities:
		return "cities:" + strings.Join(currentCities(geo["cities"]), ",")
	case DimInterests:
		return "interests:" + strings.Join(t.interestIDs(), ",")
	case DimIncludeAudiences:
		return "include_audiences:" + strings.Join(sortedStrings(t.raw["custom_audiences"], "id"), ",")
	case DimExcludeAudiences:
		return "exclude_audiences:" + strings.Join(sortedStrings(t.raw["excluded_custom_audiences"], "id"), ",")
	}
	return string(dim) + ":"
}

func (t Targeting) ageRange() (int, int) {
	if r, ok := t.raw["age_range"].([]any); ok && len(r) == 2 && t.AdvantageAudience() {
		return int(number(r[0])), int(number(r[1]))
	}
	lo, hi := int(number(t.raw["age_min"])), int(number(t.raw["age_max"]))
	if lo == 0 {
		lo = minTargetingAge
	}
	if hi == 0 {
		hi = maxTargetingAge
	}
	return lo, hi
}

func (t Targeting) gender() string {
	codes, _ := t.raw["genders"].([]any)
	if len(codes) != 1 {
		return GenderAll
	}
	switch int(number(codes[0])) {
	case metaMale:
		return GenderMale
	case metaFemale:
		return GenderFemale
	}
	return GenderAll
}

func (t Targeting) interestIDs() []string {
	groups, _ := t.raw["flexible_spec"].([]any)
	var ids []string
	for _, g := range groups {
		group, _ := g.(map[string]any)
		ids = append(ids, sortedStrings(group["interests"], "id")...)
	}
	sort.Strings(ids)
	return ids
}

// currentCities ordena igual que parseCities (por clave), para que la misma
// lista dé el mismo texto.
func currentCities(v any) []string {
	items, _ := v.([]any)
	cities := make([]CityRadius, 0, len(items))
	for _, it := range items {
		city, _ := it.(map[string]any)
		radius := number(city["radius"])
		if city["distance_unit"] == "mile" {
			radius = math.Round(radius * kmPerMile)
		}
		cities = append(cities, CityRadius{Key: str(city["key"]), RadiusKm: int(radius)})
	}
	sortCities(cities)
	out := make([]string, len(cities))
	for i, c := range cities {
		out[i] = c.String()
	}
	return out
}

// Apply devuelve una copia con el cambio aplicado; el resto queda igual.
func (t Targeting) Apply(c TargetingChange) (Targeting, error) {
	if err := c.Validate(); err != nil {
		return Targeting{}, err
	}
	if !t.HasLocation() {
		return Targeting{}, invalidTargeting("la segmentación leída de Meta está incompleta (sin ubicación); no se reescribe")
	}
	out := t.Raw()
	var err error
	switch {
	case c.Dimension == DimAge:
		err = applyAge(out, c, t.AdvantageAudience())
	case c.Dimension == DimGender:
		applyGender(out, c.Gender)
	case c.Dimension.IsLocation():
		applyLocation(out, c)
	case c.Dimension == DimInterests:
		err = applyInterests(out, c.Values)
	case c.Dimension == DimIncludeAudiences:
		setIDList(out, "custom_audiences", c.Values)
	case c.Dimension == DimExcludeAudiences:
		setIDList(out, "excluded_custom_audiences", c.Values)
	}
	if err != nil {
		return Targeting{}, err
	}
	next := Targeting{raw: out}
	return next, next.checkAudienceOverlap()
}

// checkAudienceOverlap: Meta rechaza un público incluido y excluido a la vez.
func (t Targeting) checkAudienceOverlap() error {
	excluded := map[string]bool{}
	for _, it := range t.Items(DimExcludeAudiences) {
		excluded[it.ID] = true
	}
	for _, it := range t.Items(DimIncludeAudiences) {
		if excluded[it.ID] {
			return invalidTargeting(fmt.Sprintf("el público %s quedaría incluido y excluido a la vez", it.ID))
		}
	}
	return nil
}

// applyAge: con Advantage+ la edad pedida es la sugerencia (age_range), que
// tiene que caer dentro de los límites (age_min, age_max), que no cambian;
// sin Advantage+ son los límites.
func applyAge(raw map[string]any, c TargetingChange, advantage bool) error {
	rng := []any{float64(c.AgeMin), float64(c.AgeMax)}
	if advantage {
		lo, hi := int(number(raw["age_min"])), int(number(raw["age_max"]))
		if (lo > 0 && c.AgeMin < lo) || (hi > 0 && c.AgeMax > hi) {
			return invalidTargeting(fmt.Sprintf("con Advantage+ la edad sugerida tiene que estar entre los límites del conjunto (%d a %d)", lo, hi))
		}
		raw["age_range"] = rng
		return nil
	}
	raw["age_min"], raw["age_max"] = float64(c.AgeMin), float64(c.AgeMax)
	if _, ok := raw["age_range"]; ok {
		raw["age_range"] = rng
	}
	return nil
}

func applyGender(raw map[string]any, gender string) {
	switch gender {
	case GenderMale:
		raw["genders"] = []any{float64(metaMale)}
	case GenderFemale:
		raw["genders"] = []any{float64(metaFemale)}
	default:
		delete(raw, "genders")
	}
}

// applyLocation reemplaza los lugares y conserva location_types.
func applyLocation(raw map[string]any, c TargetingChange) {
	old, _ := raw["geo_locations"].(map[string]any)
	geo := map[string]any{}
	if types, ok := old["location_types"]; ok {
		geo["location_types"] = types
	}
	switch c.Dimension {
	case DimCountries:
		geo["countries"] = toAny(c.Values)
	case DimRegions:
		regions := make([]any, len(c.Values))
		for i, k := range c.Values {
			regions[i] = map[string]any{"key": k}
		}
		geo["regions"] = regions
	case DimCities:
		cities := make([]any, len(c.Cities))
		for i, city := range c.Cities {
			cities[i] = map[string]any{"key": city.Key, "radius": float64(city.RadiusKm), "distance_unit": "kilometer"}
		}
		geo["cities"] = cities
	}
	raw["geo_locations"] = geo
}

// applyInterests reemplaza los intereses sin cambiar la lógica de la
// segmentación detallada: cada grupo de flexible_spec es un "o" y entre grupos
// es un "y". Sólo se cambia si los intereses están solos en un único grupo (o
// no hay); si se combinan con otros criterios, se rechaza.
func applyInterests(raw map[string]any, ids []string) error {
	groups, _ := raw["flexible_spec"].([]any)
	at := -1
	for i, g := range groups {
		group, _ := g.(map[string]any)
		if _, ok := group["interests"]; !ok {
			continue
		}
		if at >= 0 || len(group) > 1 {
			return invalidTargeting("la segmentación detallada combina intereses con otros criterios o en varios grupos; cambiala desde el administrador de anuncios")
		}
		at = i
	}
	var kept []any
	for i, g := range groups {
		if i != at {
			kept = append(kept, g)
		}
	}
	if len(ids) > 0 {
		kept = append(kept, map[string]any{"interests": idObjects(ids)})
	}
	if len(kept) == 0 {
		delete(raw, "flexible_spec")
		return nil
	}
	raw["flexible_spec"] = kept
	return nil
}

func setIDList(raw map[string]any, key string, ids []string) {
	if len(ids) == 0 {
		delete(raw, key)
		return
	}
	raw[key] = idObjects(ids)
}

func idObjects(ids []string) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = map[string]any{"id": id}
	}
	return out
}

func toAny(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

// sortedStrings lee una lista de textos, o de objetos tomando field.
func sortedStrings(v any, field string) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, it := range items {
		if field == "" {
			out = append(out, str(it))
			continue
		}
		obj, _ := it.(map[string]any)
		out = append(out, str(obj[field]))
	}
	sort.Strings(out)
	return out
}

// str lee un id que Meta puede mandar como texto o como número.
func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return fmt.Sprintf("%.0f", x)
	}
	return ""
}

func number(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case json.Number:
		f, _ := x.Float64()
		return f
	}
	return 0
}

// TargetingItem es un elemento de una lista de la segmentación con su nombre.
type TargetingItem struct {
	ID   string
	Name string
}

// Items devuelve los elementos de una dimensión de lista con el nombre que da
// Meta (países, regiones, ciudades, intereses y públicos).
func (t Targeting) Items(dim TargetingDimension) []TargetingItem {
	geo, _ := t.raw["geo_locations"].(map[string]any)
	var list any
	idField := "key"
	switch dim {
	case DimCountries:
		return countryItems(geo["countries"])
	case DimRegions:
		list = geo["regions"]
	case DimCities:
		list = geo["cities"]
	case DimInterests:
		return t.interestItems()
	case DimIncludeAudiences:
		list, idField = t.raw["custom_audiences"], "id"
	case DimExcludeAudiences:
		list, idField = t.raw["excluded_custom_audiences"], "id"
	}
	return namedItems(list, idField)
}

func countryItems(v any) []TargetingItem {
	codes := sortedStrings(v, "")
	out := make([]TargetingItem, len(codes))
	for i, c := range codes {
		out[i] = TargetingItem{ID: c, Name: c}
	}
	return out
}

func (t Targeting) interestItems() []TargetingItem {
	groups, _ := t.raw["flexible_spec"].([]any)
	var out []TargetingItem
	for _, g := range groups {
		group, _ := g.(map[string]any)
		out = append(out, namedItems(group["interests"], "id")...)
	}
	return out
}

func namedItems(v any, idField string) []TargetingItem {
	items, _ := v.([]any)
	out := make([]TargetingItem, 0, len(items))
	for _, it := range items {
		obj, _ := it.(map[string]any)
		out = append(out, TargetingItem{ID: str(obj[idField]), Name: str(obj["name"])})
	}
	return out
}
