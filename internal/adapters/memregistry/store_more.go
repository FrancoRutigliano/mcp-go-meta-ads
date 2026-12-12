package memregistry

import (
	"context"
	"fmt"
	"sort"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// GetSpendGuard devuelve el control del día.
func (s *Store) GetSpendGuard(_ context.Context, date string) (registry.SpendGuard, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.spend[date]
	return g, ok, nil
}

// LatestSpendGuardBefore devuelve el control más reciente anterior a date.
func (s *Store) LatestSpendGuardBefore(_ context.Context, date string) (registry.SpendGuard, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, found := s.latestBefore(date)
	return g, found, nil
}

func (s *Store) latestBefore(date string) (registry.SpendGuard, bool) {
	var best registry.SpendGuard
	found := false
	for d, g := range s.spend {
		if d < date && (!found || d > best.Date) {
			best, found = g, true
		}
	}
	return best, found
}

// EnsureSpendGuard crea la fila del día heredando tope y freno.
func (s *Store) EnsureSpendGuard(_ context.Context, date string) (registry.SpendGuard, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, found := s.ensure(date)
	return g, found, nil
}

func (s *Store) ensure(date string) (registry.SpendGuard, bool) {
	if g, ok := s.spend[date]; ok {
		return g, true
	}
	prev, ok := s.latestBefore(date)
	if !ok {
		return registry.SpendGuard{}, false
	}
	next := prev
	next.Date, next.SpentToday = date, domain.Money{}
	s.spend[date] = next
	return next, true
}

// SetDailyCap cambia sólo el tope del día.
func (s *Store) SetDailyCap(_ context.Context, date string, cap domain.Money) (registry.SpendGuard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, found := s.ensure(date)
	if !found {
		g = registry.SpendGuard{Date: date}
	}
	g.DailyCap = cap
	s.spend[date] = g
	return g, nil
}

// SetBrake activa o libera el freno del día.
func (s *Store) SetBrake(_ context.Context, date string, triggered bool, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.spend[date]
	if !ok {
		return notFound("memregistry.SetBrake", "el control de gasto del "+date)
	}
	if triggered {
		g = g.TriggerBrake(reason)
	} else {
		g = g.ReleaseBrake()
	}
	s.spend[date] = g
	return nil
}

// GetLearning devuelve una lección.
func (s *Store) GetLearning(_ context.Context, id int64) (registry.Learning, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.learnings[id]
	if !ok {
		return registry.Learning{}, notFound("memregistry.GetLearning", fmt.Sprintf("la lección %d", id))
	}
	return l, nil
}

// CreateLearning guarda una lección nueva.
func (s *Store) CreateLearning(_ context.Context, l registry.Learning) (registry.Learning, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l.ID = s.id()
	s.learnings[l.ID] = l
	return l, nil
}

// UpdateLearning reemplaza una lección si n_tests sigue siendo prevNTests.
func (s *Store) UpdateLearning(_ context.Context, l registry.Learning, prevNTests int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.learnings[l.ID]
	if !ok {
		return notFound("memregistry.UpdateLearning", fmt.Sprintf("la lección %d", l.ID))
	}
	if cur.NTests != prevNTests {
		return fmt.Errorf("%w: la lección %d", registry.ErrConflict, l.ID)
	}
	s.learnings[l.ID] = l
	return nil
}

// ListLearnings devuelve las lecciones activas filtradas.
func (s *Store) ListLearnings(_ context.Context, v registry.Variable, minConfidence float64) ([]registry.Learning, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []registry.Learning
	for _, l := range s.learnings {
		if l.Status == registry.LearningActive && (v == "" || l.Variable == v) && l.Confidence >= minConfidence {
			out = append(out, l)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Confidence > out[j].Confidence })
	return out, nil
}

// GetAdState devuelve el estado actual de un anuncio.
func (s *Store) GetAdState(_ context.Context, adID string) (registry.AdStateRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.adStates[adID]
	return r, ok, nil
}

// SaveAdState guarda el estado y su historial si el estado sigue siendo c.From.
func (s *Store) SaveAdState(_ context.Context, r registry.AdStateRecord, c registry.AdStateChange) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, exists := s.adStates[r.AdID]
	if exists != (c.From != nil) || exists && cur.State != *c.From {
		return fmt.Errorf("%w: el estado del anuncio %s cambió", registry.ErrConflict, r.AdID)
	}
	s.adStates[r.AdID] = r
	s.history = append(s.history, c)
	return nil
}

// ListAdStates devuelve el estado de todos los anuncios.
func (s *Store) ListAdStates(_ context.Context) ([]registry.AdStateRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]registry.AdStateRecord, 0, len(s.adStates))
	for _, r := range s.adStates {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AdID < out[j].AdID })
	return out, nil
}
