package postgres

import (
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func TestNumeric(t *testing.T) {
	tests := map[int64]string{0: "0.00", 5: "0.05", 150050: "1500.50", -199: "-1.99"}
	for cents, want := range tests {
		if got := numeric(domain.Money{Cents: cents}); got != want {
			t.Errorf("numeric(%d) = %q, quería %q", cents, got, want)
		}
	}
}

func TestPgArray(t *testing.T) {
	if got := pgArray([]int64{1, 22, 3}); got != "{1,22,3}" {
		t.Errorf("pgArray = %q", got)
	}
	if got := pgArray(nil); got != "{}" {
		t.Errorf("vacío = %q", got)
	}
}
