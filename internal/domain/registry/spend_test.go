package registry

import (
	"errors"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func pesos(p float64) domain.Money { return domain.MoneyFromPesos(p) }

func TestSpendGuardCheck(t *testing.T) {
	tests := []struct {
		name  string
		guard SpendGuard
		cost  domain.Money
		want  error
	}{
		{"entra en el tope", SpendGuard{SpentToday: pesos(5000), DailyCap: pesos(10000)}, pesos(4000), nil},
		{"justo en el tope", SpendGuard{SpentToday: pesos(5000), DailyCap: pesos(10000)}, pesos(5000), nil},
		{"supera el tope", SpendGuard{SpentToday: pesos(5000), DailyCap: pesos(10000)}, pesos(5001), ErrDailyCapExceeded},
		{"ya se pasó y el cambio no cuesta", SpendGuard{SpentToday: pesos(10001), DailyCap: pesos(10000)}, pesos(0), ErrDailyCapExceeded},
		{"freno activo", SpendGuard{SpentToday: pesos(0), DailyCap: pesos(10000), BrakeTriggered: true}, pesos(0), ErrBrakeActive},
		{"sin tope fijado", SpendGuard{}, pesos(0), ErrDailyCapMissing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.guard.Check(tt.cost)

			if !errors.Is(err, tt.want) && !(err == nil && tt.want == nil) {
				t.Fatalf("error = %v, quería %v", err, tt.want)
			}
		})
	}
}

func TestSpendGuardBrakeAndCap(t *testing.T) {
	g := SpendGuard{Date: "2026-12-12", DailyCap: pesos(10000)}

	braked := g.TriggerBrake("gasto sin ventas")
	if g.BrakeTriggered {
		t.Error("TriggerBrake no debe modificar el original")
	}
	if !braked.BrakeTriggered || braked.BrakeReason != "gasto sin ventas" {
		t.Errorf("freno = %+v", braked)
	}
	released := braked.ReleaseBrake()
	if released.BrakeTriggered || released.BrakeReason != "" {
		t.Errorf("liberado = %+v", released)
	}

	if _, err := g.WithCap(pesos(0)); !errors.Is(err, ErrInvalidCap) {
		t.Errorf("tope cero debería fallar: %v", err)
	}
	capped, err := g.WithCap(pesos(15000))
	if err != nil || capped.DailyCap != pesos(15000) {
		t.Errorf("tope = %+v, %v", capped, err)
	}
}

func TestGuardErrorCarriesCode(t *testing.T) {
	err := SpendGuard{DailyCap: pesos(1), BrakeTriggered: true}.Check(pesos(0))

	var ge *GuardError
	if !errors.As(err, &ge) || ge.Code != "brake_active" {
		t.Fatalf("se esperaba código brake_active, error = %v", err)
	}
}
