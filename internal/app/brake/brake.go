// Package brake es el freno de emergencia (docs/ORQUESTACION.md, sección 11):
// un trabajo fijo, sin IA, que cada hora lee el gasto del día en Meta, lo
// guarda y activa el freno si se pasó el tope o si un anuncio gasta mucho sin
// vender. Con el freno activo, confirm_action rechaza todo.
package brake

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// AdSpendReader lee el gasto por anuncio de un período.
type AdSpendReader interface {
	GetAdInsights(ctx context.Context, q domain.AdQuery) ([]domain.AdInsight, error)
}

// Store es lo que el freno toca del registro.
type Store interface {
	// RecordSpend guarda el gasto del día sin bajarlo nunca (DECISIONES.md #20).
	RecordSpend(ctx context.Context, date string, spent domain.Money) (registry.SpendGuard, bool, error)
	SetBrake(ctx context.Context, date string, triggered bool, reason string) error
}

// Result resume una corrida.
type Result struct {
	Date   string
	Spent  domain.Money
	NoCap  bool // no hay tope fijado: no hay contra qué comparar
	Braked bool
	Reason string
}

// Job es el trabajo del freno.
type Job struct {
	meta           AdSpendReader
	store          Store
	loc            *time.Location
	now            func() time.Time
	maxNoSaleSpend domain.Money
}

// New construye el trabajo. maxNoSaleSpend es lo que un anuncio puede gastar
// en el día sin ventas antes de frenar (3 veces el CPA objetivo).
func New(meta AdSpendReader, store Store, loc *time.Location, now func() time.Time, maxNoSaleSpend domain.Money) *Job {
	return &Job{meta: meta, store: store, loc: loc, now: now, maxNoSaleSpend: maxNoSaleSpend}
}

// MaxNoSaleSpend calcula 3 veces el CPA objetivo, con CPA objetivo = ticket
// promedio / ROAS mínimo (DECISIONES.md #29).
func MaxNoSaleSpend(th domain.Thresholds) domain.Money {
	if th.MinROAS <= 0 {
		return domain.Money{}
	}
	return domain.MoneyFromPesos(3 * th.AvgTicket / th.MinROAS)
}

// Run hace una pasada.
func (j *Job) Run(ctx context.Context) (Result, error) {
	local := j.now().In(j.loc)
	date := local.Format(time.DateOnly)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, j.loc)
	ads, err := j.meta.GetAdInsights(ctx, domain.AdQuery{Range: domain.DateRange{Since: day, Until: day}})
	if err != nil {
		return Result{Date: date}, fmt.Errorf("freno: no se pudo leer el gasto de hoy en Meta: %w", err)
	}
	var cents int64
	for _, a := range ads {
		cents += int64(math.Round(a.Metrics.Spend * 100))
	}
	g, found, err := j.store.RecordSpend(ctx, date, domain.Money{Cents: cents})
	if err != nil {
		return Result{Date: date}, fmt.Errorf("freno: no se pudo guardar el gasto: %w", err)
	}
	res := Result{Date: date, Spent: g.SpentToday, NoCap: !found || g.DailyCap.Cents <= 0}
	if res.NoCap {
		return res, nil
	}
	if g.BrakeTriggered {
		res.Braked, res.Reason = true, g.BrakeReason
		return res, nil
	}
	reason := j.reason(g, ads)
	if reason == "" {
		return res, nil
	}
	if err := j.store.SetBrake(ctx, date, true, reason); err != nil {
		return res, fmt.Errorf("freno: no se pudo activar: %w", err)
	}
	res.Braked, res.Reason = true, reason
	return res, nil
}

func (j *Job) reason(g registry.SpendGuard, ads []domain.AdInsight) string {
	if g.SpentToday.Cents > g.DailyCap.Cents {
		return fmt.Sprintf("el gasto de hoy (%.2f) supera el tope (%.2f)", g.SpentToday.Pesos(), g.DailyCap.Pesos())
	}
	if j.maxNoSaleSpend.Cents <= 0 {
		return ""
	}
	for _, a := range ads {
		noSales := a.Metrics.Purchases == nil || *a.Metrics.Purchases == 0
		if noSales && a.Metrics.Spend*100 >= float64(j.maxNoSaleSpend.Cents) {
			return fmt.Sprintf("el anuncio %s (%s) gastó %.2f hoy sin ventas", a.AdName, a.AdID, a.Metrics.Spend)
		}
	}
	return ""
}

// Every corre el freno ahora y después cada interval, hasta que ctx termine.
func (j *Job) Every(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		j.runAndLog(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (j *Job) runAndLog(ctx context.Context) {
	res, err := j.Run(ctx)
	switch {
	case err != nil:
		slog.Error("freno de emergencia: la pasada falló", "error", err)
	case res.Braked:
		slog.Warn("freno de emergencia ACTIVO", "fecha", res.Date, "motivo", res.Reason)
	case res.NoCap:
		slog.Warn("freno de emergencia: no hay tope de gasto fijado", "fecha", res.Date)
	default:
		slog.Info("freno de emergencia: gasto dentro del tope", "fecha", res.Date, "gasto", res.Spent.Pesos())
	}
}
