package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// campaignNameMaxLen es el largo máximo que se acepta para el nombre de una
// campaña nueva (Meta admite más, pero un nombre largo no se lee en la lista).
const campaignNameMaxLen = 100

var (
	// ErrInvalidNewCampaign: el pedido de campaña nueva está incompleto o es
	// contradictorio.
	ErrInvalidNewCampaign = errors.New("la campaña nueva no es válida")
	// ErrCampaignPartial: se creó la campaña pero no su conjunto.
	ErrCampaignPartial = errors.New("la campaña quedó a medias")
	// ErrCampaignUncertain: Meta no confirmó la creación de la campaña y no se
	// sabe si la hizo; reintentar a ciegas podría dejar dos.
	ErrCampaignUncertain = errors.New("no se sabe si Meta creó la campaña")
	// ErrPixelDrifted: el píxel de la cuenta cambió entre el propose y el
	// confirm.
	ErrPixelDrifted = errors.New("el píxel de la cuenta cambió desde que se armó la propuesta")
)

// NewCampaignRequest es lo que pide Duet: una campaña de ventas con un
// conjunto, el presupuesto diario del conjunto y la segmentación como cambios
// sobre la base (Argentina, 18 a 65 años, todos los sexos).
type NewCampaignRequest struct {
	Name        string
	DailyBudget Money
	Targeting   []TargetingChange
}

// BaseCampaignTargeting es la segmentación de partida de una campaña nueva:
// Argentina, 18 a 65, sin Advantage+ audiencia (lo pedido es un límite, no una
// sugerencia). Las ubicaciones quedan automáticas (Advantage+).
func BaseCampaignTargeting() Targeting {
	return NewTargeting(map[string]any{
		"geo_locations":        map[string]any{"countries": []any{"AR"}},
		"age_min":              float64(18),
		"age_max":              float64(65),
		"targeting_automation": map[string]any{"advantage_audience": float64(0)},
	})
}

// Validate revisa el nombre, el presupuesto y que la segmentación no repita
// partes.
func (r NewCampaignRequest) Validate() error {
	name := strings.TrimSpace(r.Name)
	switch {
	case name == "":
		return fmt.Errorf("%w: falta el nombre", ErrInvalidNewCampaign)
	case strings.Contains(name, mainValueSep):
		return fmt.Errorf("%w: el nombre no puede tener \"%s\"", ErrInvalidNewCampaign, mainValueSep)
	case utf8.RuneCountInString(name) > campaignNameMaxLen:
		return fmt.Errorf("%w: el nombre pasa de %d caracteres", ErrInvalidNewCampaign, campaignNameMaxLen)
	case r.DailyBudget.Cents <= 0:
		return fmt.Errorf("%w: el presupuesto diario tiene que ser mayor a cero", ErrInvalidNewCampaign)
	}
	seen := map[TargetingDimension]bool{}
	locations := 0
	for _, c := range r.Targeting {
		if seen[c.Dimension] {
			return fmt.Errorf("%w: cada parte de la segmentación va una vez (%s está repetida)", ErrInvalidNewCampaign, c.Dimension)
		}
		seen[c.Dimension] = true
		if c.Dimension.IsLocation() {
			locations++
		}
	}
	if locations > 1 {
		return fmt.Errorf("%w: va una sola ubicación (países, regiones o ciudades)", ErrInvalidNewCampaign)
	}
	return nil
}

// mainValueSep separa presupuesto, nombre y segmentación en el main_value.
const mainValueSep = "|"

// MainValue es lo que se aprueba de una campaña nueva: presupuesto diario,
// nombre y partes de segmentación en orden fijo, por ejemplo
// "5000.00|Ventas|age:25-45;gender:female". Con otro valor el freno no la crea.
func (r NewCampaignRequest) MainValue() string {
	parts := make([]string, len(r.Targeting))
	for i, c := range r.Targeting {
		parts[i] = c.Canonical()
	}
	return joinCampaignValue(r.DailyBudget, strings.TrimSpace(r.Name), parts)
}

func joinCampaignValue(budget Money, name string, parts []string) string {
	sorted := slices.Clone(parts)
	slices.Sort(sorted)
	v := fmt.Sprintf("%d.%02d%s%s", budget.Cents/100, budget.Cents%100, mainValueSep, name)
	if len(sorted) > 0 {
		v += mainValueSep + strings.Join(sorted, ";")
	}
	return v
}

// CanonicalCampaignValue normaliza un main_value de campaña nueva escrito a
// mano ("5000 | Ventas | gender:female;age:25-45"). budget es el monto ya
// validado por quien llama.
func CanonicalCampaignValue(budget Money, name, targeting string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("%w: falta el nombre", ErrInvalidNewCampaign)
	}
	var parts []string
	for _, raw := range strings.Split(targeting, ";") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		c, err := ParseTargetingChange(raw)
		if err != nil {
			return "", err
		}
		parts = append(parts, c.Canonical())
	}
	return joinCampaignValue(budget, name, parts), nil
}

// BuildTargeting valida el pedido y aplica cada parte sobre la base.
func (r NewCampaignRequest) BuildTargeting() (Targeting, error) {
	if err := r.Validate(); err != nil {
		return Targeting{}, err
	}
	t := BaseCampaignTargeting()
	for _, c := range r.Targeting {
		next, err := t.Apply(c)
		if err != nil {
			return Targeting{}, err
		}
		t = next
	}
	return t, nil
}

// CampaignDraft es la campaña que se crea al confirmar: el pedido validado,
// la segmentación resultante y el píxel que se leyó al proponer.
type CampaignDraft struct {
	Name          string
	DailyBudget   Money
	Changes       []TargetingChange
	Targeting     Targeting
	PixelID       string
	AudienceNames map[string]string
}

// MainValue es lo que se aprueba de esta campaña (ver NewCampaignRequest).
func (d CampaignDraft) MainValue() string {
	return NewCampaignRequest{Name: d.Name, DailyBudget: d.DailyBudget, Targeting: d.Changes}.MainValue()
}

// NewAdSet es el conjunto que se crea dentro de la campaña nueva: pausado,
// optimizado para compras del píxel.
type NewAdSet struct {
	CampaignID  string
	Name        string
	DailyBudget Money
	Targeting   Targeting
	PixelID     string
}

// AdSetNameFor es el nombre del conjunto de una campaña nueva.
func AdSetNameFor(campaignName string) string {
	return strings.TrimSpace(campaignName) + " - conjunto"
}

// CampaignPartialError: se creó la campaña (pausada, sin gasto) pero no su
// conjunto.
type CampaignPartialError struct {
	CampaignID string
	Cause      error
	// Uncertain: Meta no confirmó la creación del conjunto y puede que lo
	// haya hecho.
	Uncertain bool
}

func (e *CampaignPartialError) Error() string {
	return fmt.Sprintf("campaña %s creada sin su conjunto: %v", e.CampaignID, e.Cause)
}

// Unwrap expone ErrCampaignPartial y el motivo.
func (e *CampaignPartialError) Unwrap() []error { return []error{ErrCampaignPartial, e.Cause} }
