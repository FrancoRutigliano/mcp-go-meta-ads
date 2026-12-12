package app

import (
	"context"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

func day(d int) time.Time { return time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC) }

// point arma un día con costo por clic en enlace = spend/clicks.
func point(id string, d int, spend float64, clicks int64) domain.DailyPoint {
	return domain.DailyPoint{EntityID: id, EntityName: "conj " + id, Date: day(d),
		Metrics: domain.Metrics{Spend: spend, LinkClicks: clicks}}
}

func TestGetDailyTrend_GroupsByEntityAndSortsByDate(t *testing.T) {
	fake := &fakeReader{daily: []domain.DailyPoint{
		point("b", 2, 10, 10), point("a", 3, 10, 10), point("a", 1, 10, 10), point("b", 1, 10, 10),
	}}
	uc := NewGetDailyTrend(fake)

	res, err := uc.Execute(context.Background(), domain.LevelAdSetInsights, "", mayRange())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fake.gotDailyQ.Level != domain.LevelAdSetInsights {
		t.Errorf("nivel no propagado: %+v", fake.gotDailyQ)
	}
	if len(res.Entities) != 2 {
		t.Fatalf("esperaba 2 entidades, vinieron %d", len(res.Entities))
	}
	a := res.Entities[0]
	if a.EntityID != "a" || !a.Days[0].Date.Equal(day(1)) || !a.Days[1].Date.Equal(day(3)) {
		t.Errorf("entidad a mal agrupada u ordenada: %+v", a)
	}
	if a.TotalSpend != 20 {
		t.Errorf("gasto total = %v, esperaba 20", a.TotalSpend)
	}
}

func TestDetectFluctuations(t *testing.T) {
	stable := func() []domain.DailyPoint {
		var ps []domain.DailyPoint
		for d := 1; d <= 7; d++ {
			ps = append(ps, point("x", d, 100, 10)) // $10 por clic
		}
		return ps
	}

	cases := []struct {
		name       string
		points     []domain.DailyPoint
		wantAlerts int
		wantDir    Direction
		wantBase   bool
	}{
		{name: "estable", points: stable(), wantAlerts: 0, wantBase: true},
		{
			name:       "suba sostenida tres días",
			points:     append(stable(), point("x", 8, 200, 10), point("x", 9, 180, 10), point("x", 10, 170, 10)),
			wantAlerts: 1, wantDir: DirectionUp, wantBase: true,
		},
		{
			name:       "pico de dos días no es sostenido",
			points:     append(stable(), point("x", 8, 200, 10), point("x", 9, 200, 10), point("x", 10, 100, 10)),
			wantAlerts: 0, wantBase: true,
		},
		{
			name:       "baja sostenida",
			points:     append(stable(), point("x", 8, 40, 10), point("x", 9, 30, 10), point("x", 10, 40, 10)),
			wantAlerts: 1, wantDir: DirectionDown, wantBase: true,
		},
		{
			name:       "día con pocos clics corta la racha",
			points:     append(stable(), point("x", 8, 200, 10), point("x", 9, 200, 10), point("x", 10, 50, 2), point("x", 11, 200, 10)),
			wantAlerts: 0, wantBase: true,
		},
		{
			name:     "pocos días evaluables: sin referencia",
			points:   []domain.DailyPoint{point("x", 1, 100, 10), point("x", 2, 300, 10), point("x", 3, 300, 10), point("x", 4, 300, 10)},
			wantBase: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			base, ok, alerts := detectFluctuations(c.points)
			if ok != c.wantBase {
				t.Fatalf("baseline ok = %v, want %v", ok, c.wantBase)
			}
			if ok && base != 10 {
				t.Errorf("baseline = %v, esperaba la mediana 10", base)
			}
			if len(alerts) != c.wantAlerts {
				t.Fatalf("alertas = %d (%+v), want %d", len(alerts), alerts, c.wantAlerts)
			}
			if c.wantAlerts > 0 && alerts[0].Direction != c.wantDir {
				t.Errorf("dirección = %v, want %v", alerts[0].Direction, c.wantDir)
			}
		})
	}
}

func TestDetectFluctuations_ReportsRunBoundsAndAverage(t *testing.T) {
	var ps []domain.DailyPoint
	for d := 1; d <= 6; d++ {
		ps = append(ps, point("x", d, 100, 10))
	}
	ps = append(ps, point("x", 7, 200, 10), point("x", 8, 200, 10), point("x", 9, 200, 10))

	_, _, alerts := detectFluctuations(ps)
	if len(alerts) != 1 {
		t.Fatalf("esperaba una alerta, vinieron %d", len(alerts))
	}
	a := alerts[0]
	if !a.From.Equal(day(7)) || !a.To.Equal(day(9)) || a.Days != 3 {
		t.Errorf("límites de la racha: %+v", a)
	}
	if a.AvgDeviationPct != 100 {
		t.Errorf("desvío promedio = %v, esperaba 100", a.AvgDeviationPct)
	}
}

func TestGetDailyTrend_RejectsTooLongRange(t *testing.T) {
	fake := &fakeReader{}
	uc := NewGetDailyTrend(fake)
	_, err := uc.Execute(context.Background(), domain.LevelCampaignInsights, "", &domain.DateRange{
		Since: day(1), Until: day(1).AddDate(0, 0, domain.MaxDailyRangeDays),
	})
	if domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("Kind = %v, esperaba invalid_input", domain.KindOf(err))
	}
	if fake.called {
		t.Error("no debería consultar a Meta con un rango inválido")
	}
}

func TestDetectFluctuations_MissingDaysBreakTheRun(t *testing.T) {
	// Meta omite los días sin entrega: un hueco en el calendario también corta
	// la racha, porque no se sabe qué pasó en esos días.
	var ps []domain.DailyPoint
	for d := 1; d <= 6; d++ {
		ps = append(ps, point("x", d, 100, 10))
	}
	ps = append(ps, point("x", 7, 200, 10), point("x", 8, 200, 10), point("x", 11, 200, 10))

	_, _, alerts := detectFluctuations(ps)
	if len(alerts) != 0 {
		t.Errorf("un hueco de días no debe sumarse a la racha: %+v", alerts)
	}
}

func TestGetDailyTrend_PropagatesTruncation(t *testing.T) {
	fake := &fakeReader{daily: []domain.DailyPoint{point("a", 1, 10, 10)}, dailyTruncated: true}
	uc := NewGetDailyTrend(fake)

	res, err := uc.Execute(context.Background(), domain.LevelAdInsights, "", mayRange())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Truncated {
		t.Error("si Meta cortó la serie, el resultado debe decirlo")
	}
}
