package mailquota

import (
	"errors"
	"testing"
	"time"
)

// settings arma una configuración válida para los tests.
func settings(dailyTotal int, limits map[Kind]Limit) Settings {
	return Settings{DailyTotal: dailyTotal, Limits: limits}
}

func fullLimits(c, r, p, t Limit) map[Kind]Limit {
	return map[Kind]Limit{KindCampaign: c, KindRecovery: r, KindPurchase: p, KindTest: t}
}

func TestFreeKeepsOtherKindsReserves(t *testing.T) {
	s := settings(1000, fullLimits(Limit{Cap: 1000}, Limit{Reserve: 100, Cap: 200}, Limit{Reserve: 30, Cap: 30}, Limit{Cap: 20}))
	cases := []struct {
		name  string
		usage Usage
		kind  Kind
		want  int
	}{
		{"campaña con todo libre deja las reservas", Usage{}, KindCampaign, 870},
		{"carritos pueden usar su tope", Usage{}, KindRecovery, 200},
		{"lo reservado y gastado no se cuenta dos veces", Usage{Day: map[Kind]int{KindRecovery: 100}}, KindCampaign, 870},
		{"la campaña llena no toca la reserva de carritos", Usage{Day: map[Kind]int{KindCampaign: 870}}, KindCampaign, 0},
		{"carritos siguen teniendo lugar con la campaña llena", Usage{Day: map[Kind]int{KindCampaign: 870}}, KindRecovery, 100},
		{"el tope del tipo manda", Usage{Day: map[Kind]int{KindPurchase: 30}}, KindPurchase, 0},
		{"la prueba respeta su tope", Usage{Day: map[Kind]int{KindTest: 15}}, KindTest, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := s.Free(tc.usage, tc.kind); got != tc.want {
				t.Fatalf("Free(%s) = %d, quería %d", tc.kind, got, tc.want)
			}
		})
	}
}

func TestFreeRespectsPlanLimits(t *testing.T) {
	s := settings(1000, fullLimits(Limit{Cap: 1000}, Limit{Reserve: 100, Cap: 100}, Limit{}, Limit{}))
	s.PlanDaily = 500
	if got := s.Free(Usage{}, KindCampaign); got != 400 {
		t.Fatalf("con el plan diario de 500 y 100 reservados, campaña = %d, quería 400", got)
	}
	s.PlanDaily = 0
	s.PlanMonthly = 50000
	if got := s.Free(Usage{Month: 49950}, KindCampaign); got != 50 {
		t.Fatalf("al final del mes, campaña = %d, quería 50", got)
	}
	if got := s.Free(Usage{Month: 50000}, KindRecovery); got != 0 {
		t.Fatalf("con el mes gastado, carritos = %d, quería 0", got)
	}
}

func TestFreeNeverNegative(t *testing.T) {
	s := settings(100, fullLimits(Limit{Cap: 50}, Limit{Reserve: 50, Cap: 50}, Limit{}, Limit{}))
	// Se bajó el tope después de mandar: no tiene que dar negativo.
	if got := s.Free(Usage{Day: map[Kind]int{KindCampaign: 80}}, KindCampaign); got != 0 {
		t.Fatalf("Free = %d, quería 0", got)
	}
}

func TestAllows(t *testing.T) {
	s := settings(10, fullLimits(Limit{Cap: 10}, Limit{}, Limit{}, Limit{Cap: 5}))
	if !s.Allows(Usage{}, KindTest, 5) {
		t.Fatal("5 mails de prueba entran en un tope de 5")
	}
	if s.Allows(Usage{}, KindTest, 6) {
		t.Fatal("6 mails de prueba no entran en un tope de 5")
	}
	if s.Allows(Usage{}, KindCampaign, 0) {
		t.Fatal("0 mails no es un pedido válido")
	}
	if s.Allows(Usage{}, Kind("cumple"), 1) {
		t.Fatal("un tipo sin límites no tiene lugar")
	}
}

func TestValidate(t *testing.T) {
	ok := settings(1000, fullLimits(Limit{Cap: 900}, Limit{Reserve: 100, Cap: 100}, Limit{Reserve: 30, Cap: 30}, Limit{Cap: 20}))
	if err := ok.Validate(); err != nil {
		t.Fatalf("configuración válida rechazada: %v", err)
	}
	bad := []struct {
		name string
		edit func(Settings) Settings
	}{
		{"sin tope total", func(s Settings) Settings { s.DailyTotal = 0; return s }},
		{"plan diario negativo", func(s Settings) Settings { s.PlanDaily = -1; return s }},
		{"total más alto que el plan diario", func(s Settings) Settings { s.PlanDaily = 500; return s }},
		{"total más alto que el plan del mes", func(s Settings) Settings { s.PlanMonthly = 900; return s }},
		{"reserva más grande que el tope", func(s Settings) Settings {
			return s.WithLimit(KindRecovery, Limit{Reserve: 150, Cap: 100})
		}},
		{"tope del tipo más alto que el total", func(s Settings) Settings {
			return s.WithLimit(KindCampaign, Limit{Cap: 1001})
		}},
		{"reservas que no entran en el total", func(s Settings) Settings {
			return s.WithLimit(KindCampaign, Limit{Reserve: 900, Cap: 900})
		}},
		{"falta un tipo", func(s Settings) Settings {
			limits := map[Kind]Limit{}
			for k, l := range s.Limits {
				if k != KindTest {
					limits[k] = l
				}
			}
			s.Limits = limits
			return s
		}},
		{"tipo desconocido", func(s Settings) Settings { return s.WithLimit(Kind("cumple"), Limit{Cap: 1}) }},
		{"número absurdo", func(s Settings) Settings { s.PlanMonthly = MaxMails + 1; return s }},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.edit(ok).Validate()
			if !errors.Is(err, ErrInvalidSettings) {
				t.Fatalf("quería ErrInvalidSettings, salió %v", err)
			}
		})
	}
}

func TestWithLimitDoesNotMutate(t *testing.T) {
	s := settings(100, fullLimits(Limit{Cap: 10}, Limit{}, Limit{}, Limit{}))
	_ = s.WithLimit(KindCampaign, Limit{Cap: 50})
	if s.Limits[KindCampaign].Cap != 10 {
		t.Fatal("WithLimit cambió la configuración original")
	}
}

func TestDefaultsKeepTodaysBehaviour(t *testing.T) {
	s := Defaults(InitialCaps{Recovery: 100, Purchase: 30, Campaign: 90})
	if err := s.Validate(); err != nil {
		t.Fatalf("los valores iniciales no son válidos: %v", err)
	}
	// Hoy cada tipo tiene su tope aparte: la campaña llena no le saca nada a
	// carritos ni a post compra.
	full := Usage{Day: map[Kind]int{KindCampaign: 90, KindTest: DefaultTestCap}}
	if got := s.Free(full, KindRecovery); got != 100 {
		t.Fatalf("carritos = %d, quería 100", got)
	}
	if got := s.Free(full, KindPurchase); got != 30 {
		t.Fatalf("post compra = %d, quería 30", got)
	}
	if got := s.Free(Usage{}, KindCampaign); got != 90 {
		t.Fatalf("campaña = %d, quería 90", got)
	}
}

func TestWindowAtUsesAccountTimezone(t *testing.T) {
	loc := time.FixedZone("ART", -3*3600)
	// 1/12 a las 01:30 UTC es todavía el 30/11 en Argentina.
	w := WindowAt(time.Date(2026, 12, 1, 1, 30, 0, 0, time.UTC), loc)
	if want := time.Date(2026, 11, 30, 0, 0, 0, 0, loc); !w.Day.Equal(want) {
		t.Fatalf("día = %v, quería %v", w.Day, want)
	}
	if want := time.Date(2026, 11, 1, 0, 0, 0, 0, loc); !w.Month.Equal(want) {
		t.Fatalf("mes = %v, quería %v", w.Month, want)
	}
}

func TestReport(t *testing.T) {
	s := settings(1000, fullLimits(Limit{Cap: 900}, Limit{Reserve: 100, Cap: 100}, Limit{}, Limit{Cap: 20}))
	s.PlanMonthly = 50000
	r := s.Report(Usage{Day: map[Kind]int{KindCampaign: 500, KindRecovery: 10}, Month: 12000})
	if r.DayUsed != 510 || r.DayLimit != 1000 || r.MonthUsed != 12000 || r.MonthLimit != 50000 || r.MonthFree != 38000 {
		t.Fatalf("totales mal: %+v", r)
	}
	if len(r.Kinds) != len(Kinds()) {
		t.Fatalf("quería %d tipos, hay %d", len(Kinds()), len(r.Kinds))
	}
	for _, k := range r.Kinds {
		if k.Kind == KindCampaign && (k.Used != 500 || k.Free != 400) {
			t.Fatalf("campaña: %+v", k)
		}
		if k.Kind == KindRecovery && (k.Used != 10 || k.Free != 90 || k.Reserve != 100) {
			t.Fatalf("carritos: %+v", k)
		}
	}
}
