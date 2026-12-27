// Package memregistry implementa el registro compartido en memoria. Sirve para
// los tests y para el modo de prueba explícito; en producción se usa Postgres.
package memregistry

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// Store guarda todo en mapas protegidos por un mutex.
type Store struct {
	mu         sync.Mutex
	nextID     int64
	recs       map[int64]registry.Recommendation
	outcomes   []registry.Outcome
	executions []registry.Execution
	learnings  map[int64]registry.Learning
	adStates   map[string]registry.AdStateRecord
	history    []registry.AdStateChange
	spend      map[string]registry.SpendGuard
	holds      map[int64]heldBudgets

	lastApprovalStep int64
	hasApprovalStep  bool
	approvalFailures []time.Time
}

var _ ports.RegistryStore = (*Store)(nil)

// New crea un registro vacío.
func New() *Store {
	return &Store{
		recs:      map[int64]registry.Recommendation{},
		learnings: map[int64]registry.Learning{},
		adStates:  map[string]registry.AdStateRecord{},
		spend:     map[string]registry.SpendGuard{},
		holds:     map[int64]heldBudgets{},
	}
}

func (s *Store) id() int64 { s.nextID++; return s.nextID }

func notFound(op, what string) error {
	return domain.NewError(domain.KindNotFound, op, fmt.Errorf("no existe %s", what))
}

// CreateRecommendation guarda una recomendación nueva.
func (s *Store) CreateRecommendation(_ context.Context, r registry.Recommendation) (registry.Recommendation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.ID = s.id()
	s.recs[r.ID] = r
	return r, nil
}

// GetRecommendation devuelve una recomendación.
func (s *Store) GetRecommendation(_ context.Context, id int64) (registry.Recommendation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.recs[id]
	if !ok {
		return registry.Recommendation{}, notFound("memregistry.GetRecommendation", fmt.Sprintf("la recomendación %d", id))
	}
	return r, nil
}

// UpdateRecommendationStatus cambia el estado sólo si sigue siendo from.
func (s *Store) UpdateRecommendationStatus(_ context.Context, r registry.Recommendation, from registry.Status) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.recs[r.ID]
	if !ok {
		return notFound("memregistry.UpdateRecommendationStatus", fmt.Sprintf("la recomendación %d", r.ID))
	}
	if cur.Status != from {
		return fmt.Errorf("%w: la recomendación %d ya no está en estado %s", registry.ErrConflict, r.ID, from)
	}
	s.recs[r.ID] = r
	return nil
}

// ListRecommendations lista con filtros, de la más nueva a la más vieja.
func (s *Store) ListRecommendations(_ context.Context, f ports.RecommendationFilter) ([]registry.Recommendation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []registry.Recommendation
	for _, r := range s.recs {
		if matches(r, f) {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func matches(r registry.Recommendation, f ports.RecommendationFilter) bool {
	switch {
	case f.Status != "" && r.Status != f.Status:
		return false
	case f.TargetID != "" && r.TargetID != f.TargetID:
		return false
	case f.Variable != "" && r.Variable != f.Variable:
		return false
	case f.Since != nil && r.CreatedAt.Before(*f.Since):
		return false
	}
	return true
}

// HasFailedFingerprint indica si esa idea ya se midió sin mejorar.
func (s *Store) HasFailedFingerprint(_ context.Context, fp string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.outcomes {
		if s.recs[o.RecommendationID].Fingerprint == fp && o.Verdict != registry.VerdictImproved {
			return true, nil
		}
	}
	return false, nil
}

// LogExecution guarda una llamada de escritura.
func (s *Store) LogExecution(_ context.Context, e registry.Execution) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e.ID = s.id()
	s.executions = append(s.executions, e)
	return nil
}

// Executions devuelve una copia de las ejecuciones registradas (tests).
func (s *Store) Executions() []registry.Execution {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]registry.Execution(nil), s.executions...)
}

// RecordOutcome guarda la medición y marca la recomendación como medida.
func (s *Store) RecordOutcome(_ context.Context, o registry.Outcome) (registry.Outcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.recs[o.RecommendationID]
	if !ok || rec.Status != registry.StatusExecuted {
		return registry.Outcome{}, fmt.Errorf("%w: la recomendación %d ya no está ejecutada", registry.ErrConflict, o.RecommendationID)
	}
	rec.Status = registry.StatusMeasured
	s.recs[rec.ID] = rec
	o.ID = s.id()
	s.outcomes = append(s.outcomes, o)
	return o, nil
}

// AddOutcomeForTest agrega una medición sin tocar la recomendación (tests).
func (s *Store) AddOutcomeForTest(o registry.Outcome) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o.ID = s.id()
	s.outcomes = append(s.outcomes, o)
}

// ClaimExecution reserva la ejecución: approved → executed y suma el costo.
func (s *Store) ClaimExecution(_ context.Context, recID int64, date string, cost domain.Money, holds ...domain.BudgetHold) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.recs[recID]
	if !ok || rec.Status != registry.StatusApproved {
		return fmt.Errorf("%w: recomendación %d", registry.ErrAlreadyExecuted, recID)
	}
	g, ok := s.spend[date]
	if !ok {
		return fmt.Errorf("%w: %s", registry.ErrDailyCapMissing, date)
	}
	if len(holds) > 0 {
		cost = s.uncounted(recID, heldBudgets{date: date, holds: holds})
	}
	if err := g.Check(cost); err != nil {
		return err
	}
	g.SpentToday = domain.Money{Cents: g.SpentToday.Cents + cost.Cents}
	s.spend[date] = g
	if len(holds) > 0 {
		s.holds[recID] = heldBudgets{date: date, holds: slices.Clone(holds)}
	}
	rec.Status = registry.StatusExecuted
	s.recs[recID] = rec
	return nil
}

// ClaimReduction reserva un cambio que baja el gasto: sólo approved → executed.
func (s *Store) ClaimReduction(_ context.Context, recID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.recs[recID]
	if !ok || rec.Status != registry.StatusApproved {
		return fmt.Errorf("%w: recomendación %d", registry.ErrAlreadyExecuted, recID)
	}
	rec.Status = registry.StatusExecuted
	s.recs[recID] = rec
	return nil
}

// ReleaseExecution deshace una reserva: executed → failed y descuenta el costo.
func (s *Store) ReleaseExecution(_ context.Context, recID int64, date string, cost domain.Money) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.recs[recID]
	if !ok || rec.Status != registry.StatusExecuted {
		return fmt.Errorf("%w: la recomendación %d no estaba reservada", registry.ErrConflict, recID)
	}
	rec.Status = registry.StatusFailed
	s.recs[recID] = rec
	if held, ok := s.holds[recID]; ok {
		date, cost = held.date, s.uncounted(recID, held)
		delete(s.holds, recID)
	}
	if g, ok := s.spend[date]; ok {
		g.SpentToday = domain.Money{Cents: max(0, g.SpentToday.Cents-cost.Cents)}
		s.spend[date] = g
	}
	return nil
}
