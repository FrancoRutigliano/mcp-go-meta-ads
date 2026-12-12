package memregistry

import (
	"context"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// RecordSpend guarda el gasto del día sin bajarlo nunca.
func (s *Store) RecordSpend(_ context.Context, date string, spent domain.Money) (registry.SpendGuard, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, found := s.ensure(date)
	if !found {
		return registry.SpendGuard{}, false, nil
	}
	g.SpentToday = domain.Money{Cents: max(g.SpentToday.Cents, spent.Cents)}
	s.spend[date] = g
	return g, true, nil
}
