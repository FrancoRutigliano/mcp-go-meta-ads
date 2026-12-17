package ports

import (
	"context"

	"github.com/mashats/meta-ads-manager/internal/domain/maillearning"
)

// MailLearningStore guarda las lecciones de los mails (DECISIONES.md #59).
type MailLearningStore interface {
	CreateMailLearning(ctx context.Context, l maillearning.Learning) (maillearning.Learning, error)
	GetMailLearning(ctx context.Context, id int64) (maillearning.Learning, error)
	// UpdateMailLearning guarda l sólo si n_tests sigue siendo prevNTests;
	// registry.ErrConflict si cambió.
	UpdateMailLearning(ctx context.Context, l maillearning.Learning, prevNTests int) error
	// ListMailLearnings son las lecciones activas; v y m vacíos = todas.
	ListMailLearnings(ctx context.Context, v maillearning.Variable, m maillearning.Metric, minConfidence float64) ([]maillearning.Learning, error)
	// UnsentEmails son los ids que no son mails de recuperación que salieron.
	UnsentEmails(ctx context.Context, ids []int64) ([]int64, error)
	// UnsentCampaigns son los ids que no son campañas con algún mail enviado.
	UnsentCampaigns(ctx context.Context, ids []int64) ([]int64, error)
}
