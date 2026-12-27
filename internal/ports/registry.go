package ports

import (
	"context"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// RecommendationFilter acota la lista de recomendaciones. Campos vacíos no filtran.
type RecommendationFilter struct {
	Status   registry.Status
	TargetID string
	Since    *time.Time
	Variable registry.Variable
	Limit    int
}

// RecommendationStore guarda las recomendaciones (tabla recommendations).
type RecommendationStore interface {
	// CreateRecommendation guarda una recomendación nueva y la devuelve con su id.
	CreateRecommendation(ctx context.Context, r registry.Recommendation) (registry.Recommendation, error)
	// GetRecommendation devuelve una recomendación; domain.KindNotFound si no existe.
	GetRecommendation(ctx context.Context, id int64) (registry.Recommendation, error)
	// UpdateRecommendationStatus guarda el estado y los campos de aprobación o
	// rechazo, sólo si el estado guardado sigue siendo from; si no, devuelve
	// registry.ErrConflict.
	UpdateRecommendationStatus(ctx context.Context, r registry.Recommendation, from registry.Status) error
	// ListRecommendations lista con filtros, de la más nueva a la más vieja.
	ListRecommendations(ctx context.Context, f RecommendationFilter) ([]registry.Recommendation, error)
	// HasFailedFingerprint indica si ya hay una recomendación con ese fingerprint
	// cuyo resultado medido fue same o worse.
	HasFailedFingerprint(ctx context.Context, fingerprint string) (bool, error)
}

// ExecutionLog guarda cada llamada de escritura (tabla executions).
type ExecutionLog interface {
	LogExecution(ctx context.Context, e registry.Execution) error
}

// SpendGuardStore guarda el control de gasto diario (tabla spend_guard). Todas
// las escrituras son puntuales: nunca reemplazan la fila entera con una copia
// leída antes, para no pisar un freno o un gasto escritos en el medio.
type SpendGuardStore interface {
	// GetSpendGuard lee el control del día; found es false si no hay fila.
	GetSpendGuard(ctx context.Context, date string) (g registry.SpendGuard, found bool, err error)
	// LatestSpendGuardBefore lee el control más reciente anterior a date.
	LatestSpendGuardBefore(ctx context.Context, date string) (g registry.SpendGuard, found bool, err error)
	// EnsureSpendGuard crea la fila del día heredando tope y freno del último día
	// (sin pisar una fila existente) y la devuelve; found es false si nunca se fijó un tope.
	EnsureSpendGuard(ctx context.Context, date string) (g registry.SpendGuard, found bool, err error)
	// SetDailyCap cambia sólo el tope del día (creando la fila si hace falta).
	SetDailyCap(ctx context.Context, date string, cap domain.Money) (registry.SpendGuard, error)
	// SetBrake activa o libera el freno del día. La fila tiene que existir.
	SetBrake(ctx context.Context, date string, triggered bool, reason string) error
}

// ExecutionClaimer reserva una ejecución de forma atómica: en una sola
// transacción pasa la recomendación de approved a executed y suma el costo al
// gasto del día, sólo si entra en el tope y el freno no está activo.
type ExecutionClaimer interface {
	// ClaimExecution devuelve registry.ErrConflict si la recomendación ya no está
	// aprobada, y los errores del freno de gasto si el costo no entra.
	// Con holds, cost es su suma y sólo se agrega lo que todavía no se reservó
	// en date para cada conjunto o campaña.
	ClaimExecution(ctx context.Context, recommendationID int64, date string, cost domain.Money, holds ...domain.BudgetHold) error
	// ReleaseExecution deshace una reserva cuando Meta rechazó el cambio: pasa la
	// recomendación de executed a failed y descuenta el costo. Si se reservó con
	// holds, descuenta sólo lo que ninguna otra ejecución del día sostiene.
	ReleaseExecution(ctx context.Context, recommendationID int64, date string, cost domain.Money) error
	// ClaimReduction reserva un cambio que baja el gasto (pausar, bajar
	// presupuesto): sólo pasa la recomendación de approved a executed, sin
	// mirar tope ni freno (DECISIONES.md #27).
	ClaimReduction(ctx context.Context, recID int64) error
}

// OutcomeStore guarda las mediciones (tabla outcomes).
type OutcomeStore interface {
	// RecordOutcome guarda la medición y pasa la recomendación de executed a
	// measured en una sola transacción.
	RecordOutcome(ctx context.Context, o registry.Outcome) (registry.Outcome, error)
}

// LearningStore guarda las lecciones (tabla learnings).
type LearningStore interface {
	GetLearning(ctx context.Context, id int64) (registry.Learning, error)
	CreateLearning(ctx context.Context, l registry.Learning) (registry.Learning, error)
	// UpdateLearning guarda la lección sólo si su n_tests guardado sigue siendo
	// prevNTests; si no, devuelve registry.ErrConflict.
	UpdateLearning(ctx context.Context, l registry.Learning, prevNTests int) error
	ListLearnings(ctx context.Context, v registry.Variable, minConfidence float64) ([]registry.Learning, error)
}

// AdStateStore guarda el estado de cada anuncio y su historial.
type AdStateStore interface {
	// GetAdState devuelve el estado actual; found es false si no tiene.
	GetAdState(ctx context.Context, adID string) (s registry.AdStateRecord, found bool, err error)
	// SaveAdState guarda el estado y su historial en una transacción, sólo si el
	// estado guardado sigue siendo change.From; si no, devuelve registry.ErrConflict.
	SaveAdState(ctx context.Context, s registry.AdStateRecord, change registry.AdStateChange) error
	ListAdStates(ctx context.Context) ([]registry.AdStateRecord, error)
}

// StockChecker consulta el stock de un producto en la tienda.
type StockChecker interface {
	// InStock indica si alguna variante del producto tiene stock.
	InStock(ctx context.Context, productID string) (bool, error)
}

// ApprovalStepStore guarda el último código de aprobación usado, para que un
// código de 6 dígitos sirva una sola vez, y los códigos incorrectos, para que
// el bloqueo sobreviva a un reinicio.
type ApprovalStepStore interface {
	ConsumeApprovalStep(ctx context.Context, step int64) (bool, error)
	RecordApprovalFailure(ctx context.Context, at time.Time) error
	CountApprovalFailures(ctx context.Context, since time.Time) (int, error)
}

// RegistryStore reúne todos los puertos del registro compartido.
type RegistryStore interface {
	ApprovalStepStore
	RecommendationStore
	ExecutionLog
	SpendGuardStore
	ExecutionClaimer
	OutcomeStore
	LearningStore
	AdStateStore
}
