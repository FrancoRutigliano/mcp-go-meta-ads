package domain

import "testing"

func TestBudgetHolds(t *testing.T) {
	a := []BudgetHold{{HolderID: "1", Amount: MoneyFromPesos(6000)}, {HolderID: "2", Amount: MoneyFromPesos(1500)}}
	reordered := []BudgetHold{a[1], a[0]}

	if got := TotalHeld(a); got != MoneyFromPesos(7500) {
		t.Errorf("total = %v", got.Pesos())
	}
	if TotalHeld(nil) != (Money{}) {
		t.Error("sin presupuestos el total es cero")
	}
	cases := []struct {
		name string
		b    []BudgetHold
		want bool
	}{
		{"otro orden", reordered, true},
		{"falta uno", a[:1], false},
		{"otro monto", []BudgetHold{a[0], {HolderID: "2", Amount: MoneyFromPesos(1)}}, false},
		{"mismo monto, otro conjunto", []BudgetHold{a[0], {HolderID: "3", Amount: MoneyFromPesos(1500)}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SameHolds(a, tc.b); got != tc.want {
				t.Errorf("SameHolds = %v, want %v", got, tc.want)
			}
		})
	}
}
