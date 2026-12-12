package registry

import (
	"fmt"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// SpendGuard es el control de gasto de un día (sección 6, tabla spend_guard).
type SpendGuard struct {
	Date           string // AAAA-MM-DD
	SpentToday     domain.Money
	DailyCap       domain.Money
	BrakeTriggered bool
	BrakeReason    string
}

// Check decide si un cambio que cuesta cost puede ejecutarse hoy.
func (g SpendGuard) Check(cost domain.Money) error {
	switch {
	case g.BrakeTriggered:
		return fmt.Errorf("%w: %s", ErrBrakeActive, g.BrakeReason)
	case g.DailyCap.Cents <= 0:
		return ErrDailyCapMissing
	case g.SpentToday.Cents+cost.Cents > g.DailyCap.Cents:
		return fmt.Errorf("%w: gastado %.2f + costo %.2f > tope %.2f",
			ErrDailyCapExceeded, g.SpentToday.Pesos(), cost.Pesos(), g.DailyCap.Pesos())
	}
	return nil
}

// WithCap devuelve una copia con otro tope diario.
func (g SpendGuard) WithCap(cap domain.Money) (SpendGuard, error) {
	if cap.Cents <= 0 {
		return SpendGuard{}, ErrInvalidCap
	}
	out := g
	out.DailyCap = cap
	return out, nil
}

// TriggerBrake devuelve una copia con el freno activo.
func (g SpendGuard) TriggerBrake(reason string) SpendGuard {
	out := g
	out.BrakeTriggered = true
	out.BrakeReason = strings.TrimSpace(reason)
	return out
}

// ReleaseBrake devuelve una copia con el freno liberado.
func (g SpendGuard) ReleaseBrake() SpendGuard {
	out := g
	out.BrakeTriggered = false
	out.BrakeReason = ""
	return out
}
