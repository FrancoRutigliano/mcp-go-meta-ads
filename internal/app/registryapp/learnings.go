package registryapp

import (
	"context"
	"errors"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// UpsertLearningInput crea una lección (ID 0) o le suma evidencia (ID > 0).
// Al sumar evidencia, Variable y Statement se ignoran.
type UpsertLearningInput struct {
	ID          int64
	Variable    registry.Variable
	Statement   string
	EvidenceIDs []int64
	EffectPct   float64
	Confidence  float64
}

// UpsertLearning crea o actualiza una lección (DECISIONES.md #12).
func (s *Service) UpsertLearning(ctx context.Context, in UpsertLearningInput) (registry.Learning, error) {
	if in.ID == 0 {
		l, err := registry.NewLearning(in.Variable, in.Statement, in.EvidenceIDs, in.EffectPct, in.Confidence, s.now())
		if err != nil {
			return registry.Learning{}, err
		}
		return s.store.CreateLearning(ctx, l)
	}
	cur, err := s.store.GetLearning(ctx, in.ID)
	if err != nil {
		return registry.Learning{}, err
	}
	updated, err := cur.AddEvidence(in.EvidenceIDs, in.EffectPct, in.Confidence, s.now())
	if err != nil {
		return registry.Learning{}, err
	}
	if err := s.store.UpdateLearning(ctx, updated, cur.NTests); err != nil {
		return registry.Learning{}, err
	}
	return updated, nil
}

// GetLearnings devuelve las lecciones activas.
func (s *Service) GetLearnings(ctx context.Context, v registry.Variable, minConfidence float64) ([]registry.Learning, error) {
	return s.store.ListLearnings(ctx, v, minConfidence)
}

// SetAdState cambia el estado de un anuncio y guarda el historial.
func (s *Service) SetAdState(ctx context.Context, adID string, to registry.AdState, reason string) (registry.AdStateRecord, error) {
	if to == registry.AdPaused {
		if err := s.requirePausedInMeta(ctx, adID); err != nil {
			return registry.AdStateRecord{}, err
		}
	}
	cur, found, err := s.store.GetAdState(ctx, adID)
	if err != nil {
		return registry.AdStateRecord{}, err
	}
	var current *registry.AdStateRecord
	if found {
		current = &cur
	}
	next, change, err := registry.ChangeAdState(current, adID, to, reason, s.now())
	if err != nil {
		return registry.AdStateRecord{}, err
	}
	if err := s.store.SaveAdState(ctx, next, change); err != nil {
		return registry.AdStateRecord{}, err
	}
	return next, nil
}

// GetAdStates devuelve el estado actual de todos los anuncios.
func (s *Service) GetAdStates(ctx context.Context) ([]registry.AdStateRecord, error) {
	return s.store.ListAdStates(ctx)
}

// ErrAdStillRunning: se quiso registrar como pausado un anuncio que en Meta no
// está pausado él mismo (aunque su conjunto o campaña lo estén).
var ErrAdStillRunning = errors.New("el anuncio no está pausado en Meta (si sólo está pausado su conjunto o su campaña, vuelve a gastar cuando se reactiven): primero pausalo con propose_ad_status y confirm_action, después registralo como pausado")

// requirePausedInMeta: el ciclo no puede decir "pausado" si el anuncio no está
// pausado en Meta. Si Meta no responde, no se registra.
func (s *Service) requirePausedInMeta(ctx context.Context, adID string) error {
	if s.ads == nil {
		return nil
	}
	ad, err := s.ads.GetAd(ctx, adID)
	if err != nil {
		return err
	}
	if !ad.IsPaused() {
		return domain.NewError(domain.KindInvalidInput, "registryapp.SetAdState", ErrAdStillRunning)
	}
	return nil
}
