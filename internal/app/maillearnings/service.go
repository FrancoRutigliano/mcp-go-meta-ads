// Package maillearnings guarda y lee las lecciones de los mails
// (DECISIONES.md #59). Escribe sólo en la base: no necesita aprobación.
package maillearnings

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/maillearning"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// Input crea una lección (ID 0) o le suma evidencia (ID > 0). Al sumar
// evidencia, Variable, Metric y Statement se ignoran.
type Input struct {
	ID                  int64
	Variable            maillearning.Variable
	Metric              maillearning.Metric
	Statement           string
	EvidenceEmailIDs    []int64
	EvidenceCampaignIDs []int64
	EffectPct           float64
	Confidence          float64
}

// Service son las lecciones de los mails.
type Service struct {
	store ports.MailLearningStore
	now   func() time.Time
}

// New arma el servicio.
func New(store ports.MailLearningStore, now func() time.Time) *Service {
	return &Service{store: store, now: now}
}

// Upsert crea una lección o le suma mails. La evidencia tiene que ser de
// mails de recuperación que salieron.
func (s *Service) Upsert(ctx context.Context, in Input) (maillearning.Learning, error) {
	const op = "maillearnings.Upsert"
	if err := s.requireSent(ctx, op, in); err != nil {
		return maillearning.Learning{}, err
	}
	ev := maillearning.Evidence{EmailIDs: in.EvidenceEmailIDs, CampaignIDs: in.EvidenceCampaignIDs}
	if in.ID == 0 {
		l, err := maillearning.New(in.Variable, in.Metric, in.Statement, ev, in.EffectPct, in.Confidence, s.now())
		if err != nil {
			return maillearning.Learning{}, domain.NewError(domain.KindInvalidInput, op, err)
		}
		return s.store.CreateMailLearning(ctx, l)
	}
	cur, err := s.store.GetMailLearning(ctx, in.ID)
	if err != nil {
		return maillearning.Learning{}, err
	}
	updated, err := cur.AddEvidence(ev, in.EffectPct, in.Confidence, s.now())
	if err != nil {
		return maillearning.Learning{}, domain.NewError(domain.KindInvalidInput, op, err)
	}
	if err := s.store.UpdateMailLearning(ctx, updated, cur.NTests); err != nil {
		return maillearning.Learning{}, err
	}
	return updated, nil
}

// List devuelve las lecciones activas; v y m vacíos = todas.
func (s *Service) List(ctx context.Context, v maillearning.Variable, m maillearning.Metric, minConfidence float64) ([]maillearning.Learning, error) {
	const op = "maillearnings.List"
	switch {
	case v != "" && !slices.Contains(maillearning.Variables, v):
		return nil, invalid(op, fmt.Sprintf("variable desconocida %q (va una de %v)", v, maillearning.Variables))
	case m != "" && !slices.Contains(maillearning.Metrics, m):
		return nil, invalid(op, fmt.Sprintf("métrica desconocida %q (va una de %v)", m, maillearning.Metrics))
	case minConfidence < 0 || minConfidence > 1:
		return nil, invalid(op, "min_confidence va de 0 a 1")
	}
	return s.store.ListMailLearnings(ctx, v, m, minConfidence)
}

func (s *Service) requireSent(ctx context.Context, op string, in Input) error {
	if len(in.EvidenceEmailIDs) > 0 {
		unsent, err := s.store.UnsentEmails(ctx, in.EvidenceEmailIDs)
		if err != nil {
			return err
		}
		if len(unsent) > 0 {
			return invalid(op, fmt.Sprintf("estos mails no existen o no salieron: %v (los ids salen de get_email_results)", unsent))
		}
	}
	if len(in.EvidenceCampaignIDs) > 0 {
		unsent, err := s.store.UnsentCampaigns(ctx, in.EvidenceCampaignIDs)
		if err != nil {
			return err
		}
		if len(unsent) > 0 {
			return invalid(op, fmt.Sprintf("estas campañas no existen o no mandaron ningún mail: %v (los ids salen de get_mail_campaigns)", unsent))
		}
	}
	return nil // el dominio explica si falta la evidencia
}

func invalid(op, msg string) error {
	return domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("%w: %s", maillearning.ErrInvalidLearning, msg))
}
