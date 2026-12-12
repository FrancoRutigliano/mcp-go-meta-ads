package brake

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/memregistry"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

type fakeMeta struct {
	ads []domain.AdInsight
	err error
	got domain.AdQuery
}

func (f *fakeMeta) GetAdInsights(_ context.Context, q domain.AdQuery) ([]domain.AdInsight, error) {
	f.got = q
	return f.ads, f.err
}

func ad(id string, spend float64, purchases int64) domain.AdInsight {
	p := purchases
	return domain.AdInsight{AdID: id, AdName: "Anuncio " + id, Metrics: domain.Metrics{Spend: spend, Purchases: &p}}
}

// 1:30 UTC del 13 = 22:30 del 12 en Buenos Aires.
var now = time.Date(2026, 12, 13, 1, 30, 0, 0, time.UTC)

const today = "2026-12-12"

func setup(t *testing.T, meta *fakeMeta, cap float64) (*Job, *memregistry.Store) {
	t.Helper()
	loc, _ := time.LoadLocation("America/Argentina/Buenos_Aires")
	store := memregistry.New()
	if cap > 0 {
		if _, err := store.SetDailyCap(context.Background(), today, domain.MoneyFromPesos(cap)); err != nil {
			t.Fatal(err)
		}
	}
	return New(meta, store, loc, func() time.Time { return now }, domain.MoneyFromPesos(120000)), store
}

func TestUnderCapRecordsSpendWithoutBraking(t *testing.T) {
	meta := &fakeMeta{ads: []domain.AdInsight{ad("1", 3000, 1), ad("2", 2000.5, 0)}}
	job, store := setup(t, meta, 10000)

	res, err := job.Run(context.Background())

	if err != nil || res.Braked || res.Spent != domain.MoneyFromPesos(5000.5) {
		t.Fatalf("%+v %v", res, err)
	}
	g, _, _ := store.GetSpendGuard(context.Background(), today)
	if g.SpentToday != domain.MoneyFromPesos(5000.5) || g.BrakeTriggered {
		t.Fatalf("guard %+v", g)
	}
	if got := meta.got.Range.Since.In(job.loc).Format(time.DateOnly); got != today {
		t.Errorf("lee el día %s, quería el de Argentina %s", got, today)
	}
}

// Criterio de aceptación del paso 7: con gasto por encima del tope, el freno
// queda activo (y confirm_action rechaza todo, ver guards).
func TestOverCapTriggersBrake(t *testing.T) {
	job, store := setup(t, &fakeMeta{ads: []domain.AdInsight{ad("1", 12000, 2)}}, 10000)

	res, err := job.Run(context.Background())

	if err != nil || !res.Braked || !strings.Contains(res.Reason, "tope") {
		t.Fatalf("%+v %v", res, err)
	}
	if g, _, _ := store.GetSpendGuard(context.Background(), today); !g.BrakeTriggered {
		t.Fatal("el freno tiene que quedar activo")
	}
}

func TestAdSpendingWithoutSalesTriggersBrake(t *testing.T) {
	job, store := setup(t, &fakeMeta{ads: []domain.AdInsight{ad("7", 130000, 0)}}, 500000)

	res, _ := job.Run(context.Background())

	if !res.Braked || !strings.Contains(res.Reason, "Anuncio 7") {
		t.Fatalf("%+v", res)
	}
	if g, _, _ := store.GetSpendGuard(context.Background(), today); !g.BrakeTriggered {
		t.Fatal("freno")
	}
}

func TestCommittedSpendIsNeverLowered(t *testing.T) {
	job, store := setup(t, &fakeMeta{ads: []domain.AdInsight{ad("1", 1000, 1)}}, 10000)
	// Hoy ya se reservaron 4000 por ejecuciones aprobadas.
	if _, _, err := store.RecordSpend(context.Background(), today, domain.MoneyFromPesos(4000)); err != nil {
		t.Fatal(err)
	}

	res, _ := job.Run(context.Background())

	if res.Spent != domain.MoneyFromPesos(4000) {
		t.Fatalf("gasto %v: tiene que quedar el mayor", res.Spent.Pesos())
	}
}

func TestAlreadyBrakedKeepsOriginalReason(t *testing.T) {
	job, store := setup(t, &fakeMeta{ads: []domain.AdInsight{ad("1", 12000, 0)}}, 10000)
	_ = store.SetBrake(context.Background(), today, true, "lo frenó Franco")

	res, _ := job.Run(context.Background())

	g, _, _ := store.GetSpendGuard(context.Background(), today)
	if !res.Braked || g.BrakeReason != "lo frenó Franco" {
		t.Fatalf("%+v %+v", res, g)
	}
}

func TestNoCapAndMetaErrors(t *testing.T) {
	job, _ := setup(t, &fakeMeta{ads: []domain.AdInsight{ad("1", 12000, 0)}}, 0)
	if res, err := job.Run(context.Background()); err != nil || res.Braked || !res.NoCap {
		t.Fatalf("sin tope no hay contra qué comparar: %+v %v", res, err)
	}
	job, _ = setup(t, &fakeMeta{err: errors.New("meta caída")}, 10000)
	if _, err := job.Run(context.Background()); err == nil {
		t.Fatal("el error de Meta se informa")
	}
}

func TestMaxNoSaleSpend(t *testing.T) {
	if got := MaxNoSaleSpend(domain.Thresholds{AvgTicket: 80000, MinROAS: 2}); got != domain.MoneyFromPesos(120000) {
		t.Errorf("= %v", got.Pesos())
	}
	if got := MaxNoSaleSpend(domain.Thresholds{AvgTicket: 80000}); got.Cents != 0 {
		t.Errorf("sin ROAS mínimo = %v", got.Pesos())
	}
}

func TestEveryRunsOnceAndStopsOnCancel(t *testing.T) {
	for _, meta := range []*fakeMeta{
		{ads: []domain.AdInsight{ad("1", 100, 1)}},
		{ads: []domain.AdInsight{ad("1", 99999, 1)}},
		{err: errors.New("caída")},
	} {
		job, _ := setup(t, meta, 10000)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		job.Every(ctx, time.Hour) // corre una vez y sale
		if meta.got.Range.Since.IsZero() {
			t.Error("tiene que haber corrido una vez")
		}
	}
	job, _ := setup(t, &fakeMeta{}, 0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	job.Every(ctx, time.Hour)
}
