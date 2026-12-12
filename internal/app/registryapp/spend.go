package registryapp

import (
	"context"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// PeekSpendGuard muestra el control de hoy sin escribir nada. Si hoy todavía
// no tiene fila, muestra lo que heredaría del último día (gasto en cero):
// es lo mismo que van a aplicar los frenos (DECISIONES.md #15).
func (s *Service) PeekSpendGuard(ctx context.Context) (registry.SpendGuard, bool, error) {
	date := s.today()
	g, found, err := s.store.GetSpendGuard(ctx, date)
	if err != nil || found {
		return g, found, err
	}
	prev, found, err := s.store.LatestSpendGuardBefore(ctx, date)
	if err != nil || !found {
		return registry.SpendGuard{Date: date}, false, err
	}
	next := prev
	next.Date, next.SpentToday = date, domain.Money{}
	return next, true, nil
}

// SetDailyCap fija el tope de gasto diario desde hoy. Requiere una aprobación
// verificada de Franco. Sólo cambia el tope: el freno y el gasto se conservan.
func (s *Service) SetDailyCap(ctx context.Context, cap domain.Money, by, proof string) (registry.SpendGuard, error) {
	if _, err := s.verify(ctx, ApprovalRequest{Action: ActionSetDailyCap, ApprovedBy: by, Proof: proof}); err != nil {
		return registry.SpendGuard{}, err
	}
	if cap.Cents <= 0 {
		return registry.SpendGuard{}, registry.ErrInvalidCap
	}
	return s.store.SetDailyCap(ctx, s.today(), cap)
}
