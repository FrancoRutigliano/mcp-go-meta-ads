// Package customerapp hace la copia diaria de los clientes de Tiendanube en
// Postgres, la muestra a Duet en grupos y borra los datos de quien lo pide
// (DECISIONES.md #61).
package customerapp

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/customer"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// CheckInterval es cada cuánto se revisa si toca la copia del día.
const CheckInterval = 15 * time.Minute

// RetryBackoff es lo mínimo que se espera después de una copia fallida: cada
// intento son unos 60 pedidos a la API que comparten el límite de Tiendanube
// con el stock y los mails.
const RetryBackoff = time.Hour

// maxDetail acota el motivo de una copia fallida.
const maxDetail = 300

// Service es la copia de clientes.
type Service struct {
	source ports.CustomerSource
	store  ports.CustomerStore
	now    func() time.Time
}

// New arma el servicio.
func New(source ports.CustomerSource, store ports.CustomerStore, now func() time.Time) *Service {
	return &Service{source: source, store: store, now: now}
}

// Sync trae todos los clientes y sus compras y cambia la copia entera. Si
// algo falla, la copia anterior queda como estaba. Toda corrida queda anotada.
func (s *Service) Sync(ctx context.Context) (customer.Sync, error) {
	run := customer.Sync{StartedAt: s.now()}
	err := s.replace(ctx, &run)
	run.FinishedAt, run.OK = s.now(), err == nil
	if err != nil {
		run.Detail = truncate(err.Error(), maxDetail)
	}
	// La corrida se anota aunque se haya cancelado el contexto del trabajo.
	if recErr := s.store.RecordCustomerSync(context.WithoutCancel(ctx), run); recErr != nil {
		if err != nil {
			return run, fmt.Errorf("%w (además no se pudo anotar la corrida: %v)", err, recErr)
		}
		return run, recErr
	}
	return run, err
}

func (s *Service) replace(ctx context.Context, run *customer.Sync) error {
	customers, err := s.source.ListCustomers(ctx)
	if err != nil {
		return err
	}
	purchases, err := s.source.ListPurchases(ctx)
	if err != nil {
		return err
	}
	redacted, err := s.store.RedactedCustomerIDs(ctx)
	if err != nil {
		return err
	}
	records := customer.Summarize(customers, purchases, redacted)
	paidOrders := 0
	for _, r := range records {
		paidOrders += r.PaidOrders
	}
	if err := s.checkShrink(ctx, len(records), paidOrders); err != nil {
		return err
	}
	if err := s.store.ReplaceCustomers(ctx, records, run.StartedAt); err != nil {
		return err
	}
	run.Customers, run.PaidOrders = len(records), paidOrders
	return nil
}

// checkShrink frena una copia con menos de la mitad de los clientes o de las
// compras de la anterior: si Tiendanube devolvió los pedidos vacíos o cortados,
// todos quedarían como que nunca compraron.
func (s *Service) checkShrink(ctx context.Context, customers, paidOrders int) error {
	const op = "customerapp.Sync"
	previous, err := s.store.CustomerCount(ctx)
	if err != nil {
		return err
	}
	if err := customer.CheckShrink(previous, customers); err != nil {
		return domain.NewError(domain.KindUpstream, op, fmt.Errorf("clientes: %w", err))
	}
	last, found, err := s.store.LastGoodCustomerSync(ctx)
	if err != nil {
		return err
	}
	if found {
		if err := customer.CheckShrink(last.PaidOrders, paidOrders); err != nil {
			return domain.NewError(domain.KindUpstream, op, fmt.Errorf("compras: %w", err))
		}
	}
	return nil
}

// RunIfDue hace la copia si toca (ver customer.Due). ran dice si corrió.
func (s *Service) RunIfDue(ctx context.Context) (ran bool, run customer.Sync, err error) {
	last, found, err := s.store.LastGoodCustomerSync(ctx)
	if err != nil {
		return false, customer.Sync{}, err
	}
	var lastOK time.Time
	if found {
		lastOK = last.StartedAt
	}
	if !customer.Due(lastOK, s.now()) {
		return false, customer.Sync{}, nil
	}
	latest, found, err := s.store.LastCustomerSync(ctx)
	if err != nil {
		return false, customer.Sync{}, err
	}
	if found && !latest.OK && s.now().Sub(latest.FinishedAt) < RetryBackoff {
		return false, customer.Sync{}, nil
	}
	run, err = s.Sync(ctx)
	return true, run, err
}

// Every revisa cada interval si toca la copia, hasta que se cancele ctx.
func (s *Service) Every(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		s.runAndLog(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) runAndLog(ctx context.Context) {
	ran, run, err := s.RunIfDue(ctx)
	switch {
	case err != nil:
		slog.Error("copia de clientes: falló; queda la anterior y se reintenta en la próxima revisión", "error", err)
	case ran:
		slog.Info("copia de clientes lista", "clientes", run.Customers, "compras_pagadas", run.PaidOrders,
			"duracion", run.FinishedAt.Sub(run.StartedAt).Round(time.Second).String())
	}
}

// View es lo que ve Duet: el estado de la copia, el panorama y un grupo.
type View struct {
	LastSync     *customer.Sync
	LastGoodSync *customer.Sync
	Overview     customer.Overview
	Segment      customer.Segment
}

// Customers arma la vista para el filtro f.
func (s *Service) Customers(ctx context.Context, f customer.Filter) (View, error) {
	const op = "customerapp.Customers"
	if err := f.Validate(); err != nil {
		return View{}, domain.NewError(domain.KindInvalidInput, op, err)
	}
	var v View
	last, found, err := s.store.LastCustomerSync(ctx)
	if err != nil {
		return View{}, err
	}
	if found {
		v.LastSync = &last
	}
	good, found, err := s.store.LastGoodCustomerSync(ctx)
	if err != nil {
		return View{}, err
	}
	if found {
		v.LastGoodSync = &good
	}
	now := s.now()
	if v.Overview, err = s.store.CustomerOverview(ctx, now); err != nil {
		return View{}, err
	}
	if v.Segment, err = s.store.FindCustomers(ctx, f, now); err != nil {
		return View{}, err
	}
	return v, nil
}

// Redact borra los datos de un cliente que lo pidió en Tiendanube.
func (s *Service) Redact(ctx context.Context, r customer.Redaction) error {
	const op = "customerapp.Redact"
	if err := r.Validate(); err != nil {
		return domain.NewError(domain.KindInvalidInput, op, err)
	}
	return s.store.RedactCustomer(ctx, r, s.now())
}

// RedactStore borra la copia entera (la tienda desinstaló la app).
func (s *Service) RedactStore(ctx context.Context) error {
	return s.store.RedactStore(ctx)
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
