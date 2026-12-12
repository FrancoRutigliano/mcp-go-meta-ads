package registryapp

import (
	"context"

	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// Acciones que requieren una aprobación verificada de Franco.
const (
	ActionApproveRecommendation = "approve_recommendation"
	ActionSetDailyCap           = "set_daily_cap"
)

// ApprovalRequest describe lo que se quiere aprobar. Proof es la prueba que
// trae la llamada (código, firma); su formato depende del verificador.
type ApprovalRequest struct {
	Action     string
	SubjectID  int64 // id de la recomendación; 0 para el tope diario
	ApprovedBy string
	Proof      string
}

// ApprovalVerifier decide si una aprobación es realmente de Franco
// (DECISIONES.md #3). Devuelve la identidad verificada, que es la que se
// guarda como approved_by: nunca el nombre que manda quien llama.
type ApprovalVerifier interface {
	Verify(ctx context.Context, r ApprovalRequest) (identity string, err error)
}

// ErrApprovalUnverified: no se pudo verificar que la aprobación sea de Franco.
var ErrApprovalUnverified = &registry.GuardError{
	Code:    "approval_unverified",
	Message: "no se pudo verificar que la aprobación sea de Franco",
}

// DenyAll rechaza toda aprobación. Es el verificador de producción mientras
// Franco no elija el mecanismo: falla cerrado.
type DenyAll struct{}

// Verify siempre rechaza.
func (DenyAll) Verify(context.Context, ApprovalRequest) (string, error) {
	return "", ErrApprovalUnverified
}

// verify llama al verificador y exige una identidad no vacía.
func (s *Service) verify(ctx context.Context, r ApprovalRequest) (string, error) {
	identity, err := s.verifier.Verify(ctx, r)
	if err != nil {
		return "", err
	}
	if identity == "" {
		return "", ErrApprovalUnverified
	}
	return identity, nil
}
