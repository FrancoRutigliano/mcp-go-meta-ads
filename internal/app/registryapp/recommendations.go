package registryapp

import (
	"context"
	"fmt"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// WarnRepeatedFailedFingerprint avisa que la misma idea ya se probó sin mejorar.
const WarnRepeatedFailedFingerprint = "repeated_failed_fingerprint"

// LogRecommendation registra una recomendación en estado proposed. La guarda
// igual si repite una idea fallida, pero devuelve la advertencia.
func (s *Service) LogRecommendation(ctx context.Context, in registry.NewRecommendationInput) (registry.Recommendation, string, error) {
	rec, err := registry.NewRecommendation(in, s.now())
	if err != nil {
		return registry.Recommendation{}, "", err
	}
	failed, err := s.store.HasFailedFingerprint(ctx, rec.Fingerprint)
	if err != nil {
		return registry.Recommendation{}, "", err
	}
	saved, err := s.store.CreateRecommendation(ctx, rec)
	if err != nil {
		return registry.Recommendation{}, "", err
	}
	if failed {
		return saved, WarnRepeatedFailedFingerprint, nil
	}
	return saved, "", nil
}

// RecommendationQuery son los filtros de la lista. Since es AAAA-MM-DD en la
// zona horaria de la cuenta; vacío no filtra.
type RecommendationQuery struct {
	Status   registry.Status
	TargetID string
	Since    string
	Variable registry.Variable
	Limit    int
}

// ListRecommendations lista recomendaciones con filtros.
func (s *Service) ListRecommendations(ctx context.Context, q RecommendationQuery) ([]registry.Recommendation, error) {
	f := ports.RecommendationFilter{Status: q.Status, TargetID: q.TargetID, Variable: q.Variable, Limit: q.Limit}
	if q.Since != "" {
		since, err := time.ParseInLocation(time.DateOnly, q.Since, s.loc)
		if err != nil {
			return nil, domain.NewError(domain.KindInvalidInput, "registryapp.ListRecommendations",
				fmt.Errorf("since tiene que ser AAAA-MM-DD (recibido %q)", q.Since))
		}
		f.Since = &since
	}
	return s.store.ListRecommendations(ctx, f)
}

// ApproveRecommendation aprueba una recomendación, sólo si el verificador
// confirma que la aprobación es de Franco. El estado se revisa antes de
// verificar: un código sirve una sola vez y no se gasta en una recomendación
// que ya no se puede aprobar.
func (s *Service) ApproveRecommendation(ctx context.Context, id int64, by, proof string) (registry.Recommendation, error) {
	rec, err := s.store.GetRecommendation(ctx, id)
	if err != nil {
		return registry.Recommendation{}, err
	}
	if _, err := rec.Approve("pendiente de verificar", s.now()); err != nil {
		return registry.Recommendation{}, err
	}
	req := ApprovalRequest{Action: ActionApproveRecommendation, SubjectID: id, ApprovedBy: by, Proof: proof}
	identity, err := s.verify(ctx, req)
	if err != nil {
		return registry.Recommendation{}, err
	}
	approved, err := rec.Approve(identity, s.now())
	if err != nil {
		return registry.Recommendation{}, err
	}
	if err := s.store.UpdateRecommendationStatus(ctx, approved, rec.Status); err != nil {
		return registry.Recommendation{}, err
	}
	return approved, nil
}

// RejectRecommendation rechaza una recomendación. No necesita verificación:
// rechazar nunca gasta plata.
func (s *Service) RejectRecommendation(ctx context.Context, id int64, reason string) (registry.Recommendation, error) {
	rec, err := s.store.GetRecommendation(ctx, id)
	if err != nil {
		return registry.Recommendation{}, err
	}
	rejected, err := rec.Reject(reason)
	if err != nil {
		return registry.Recommendation{}, err
	}
	if err := s.store.UpdateRecommendationStatus(ctx, rejected, rec.Status); err != nil {
		return registry.Recommendation{}, err
	}
	return rejected, nil
}

// LogOutcome mide una recomendación ejecutada y la marca como medida.
func (s *Service) LogOutcome(ctx context.Context, id int64, in registry.OutcomeInput) (registry.Outcome, error) {
	rec, err := s.store.GetRecommendation(ctx, id)
	if err != nil {
		return registry.Outcome{}, err
	}
	o, err := registry.Measure(rec, in, s.now())
	if err != nil {
		return registry.Outcome{}, err
	}
	// Guarda el resultado y marca la recomendación como medida en una transacción.
	return s.store.RecordOutcome(ctx, o)
}

// GetRecommendation devuelve una recomendación por id.
func (s *Service) GetRecommendation(ctx context.Context, id int64) (registry.Recommendation, error) {
	return s.store.GetRecommendation(ctx, id)
}
