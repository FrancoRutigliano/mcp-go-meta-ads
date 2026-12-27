package memregistry

import (
	"context"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// Mismo comportamiento que en Postgres (DECISIONES.md #66): la reserva se
// suelta con la última ejecución que la sostiene, en el día en que se hizo.
func TestSharedHoldIsFreedByTheLastExecution(t *testing.T) {
	const day, nextDay = "2026-12-12", "2026-12-13"
	ctx, s := context.Background(), New()
	six := domain.MoneyFromPesos(6000)
	hold := domain.BudgetHold{HolderID: "201", Amount: six}
	for _, d := range []string{day, nextDay} {
		if _, err := s.SetDailyCap(ctx, d, six); err != nil {
			t.Fatal(err)
		}
	}
	wantSpent := func(step, date string, want domain.Money) {
		t.Helper()
		if g, _, err := s.GetSpendGuard(ctx, date); err != nil || g.SpentToday != want {
			t.Fatalf("%s: gasto %v, want %v (%v)", step, g.SpentToday.Pesos(), want.Pesos(), err)
		}
	}
	claim := func(date string) int64 {
		t.Helper()
		now := time.Now()
		rec, err := s.CreateRecommendation(ctx, registry.Recommendation{Status: registry.StatusApproved, ApprovedAt: &now})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ClaimExecution(ctx, rec.ID, date, six, hold); err != nil {
			t.Fatal(err)
		}
		return rec.ID
	}

	first, second := claim(day), claim(day)
	wantSpent("dos en el mismo conjunto", day, six)
	claim(nextDay)
	wantSpent("otro día vuelve a contar", nextDay, six)

	// Meta contesta pasada la medianoche: se descuenta del día de la reserva.
	for _, step := range []struct {
		name string
		id   int64
		want domain.Money
	}{{"la otra la sostiene", first, six}, {"nadie la sostiene", second, domain.Money{}}} {
		if err := s.ReleaseExecution(ctx, step.id, nextDay, six); err != nil {
			t.Fatal(err)
		}
		wantSpent(step.name, day, step.want)
		wantSpent(step.name+": el otro día no cambia", nextDay, six)
	}
}
