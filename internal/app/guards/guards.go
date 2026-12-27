// Package guards implementa los frenos que usan todas las herramientas que
// escriben (docs/ORQUESTACION.md, paso 2 de la sección 14). Ante cualquier
// duda, rechaza: un freno que no puede verificar algo falla cerrado.
package guards

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// MaxApprovalAge: una aprobación más vieja que esto ya no autoriza nada
// (DECISIONES.md #18). Cubre de una revisión de Duet a la del día siguiente.
const MaxApprovalAge = 48 * time.Hour

// RecommendationReader es lo que los frenos necesitan leer del registro.
type RecommendationReader interface {
	GetRecommendation(ctx context.Context, id int64) (registry.Recommendation, error)
}

// SpendEnsurer devuelve el control de gasto del día, con arrastre del anterior.
type SpendEnsurer interface {
	EnsureSpendGuard(ctx context.Context, date string) (registry.SpendGuard, bool, error)
}

// Deps son las dependencias de los frenos.
type Deps struct {
	Recs    RecommendationReader
	Spend   SpendEnsurer
	Claimer ports.ExecutionClaimer
	Stock   ports.StockChecker
	Log     ports.ExecutionLog
}

// Change describe el cambio concreto que una herramienta quiere aplicar.
type Change struct {
	TargetID  string
	Type      registry.Type
	MainValue string              // el valor que cambia; tiene que ser el aprobado
	Variables []registry.Variable // variables que modifica el cambio
	Cost      domain.Money        // gasto adicional del día; no puede superar lo estimado
	// Holds reparte Cost entre los conjuntos o campañas que lo administran: lo
	// que ya se reservó hoy para cada uno no se vuelve a sumar
	// (DECISIONES.md #66). Vacío: se suma Cost entero.
	Holds     []domain.BudgetHold
	ProductID string // producto de Tiendanube; vacío si no aplica
	// ReducesSpend: pausar o bajar presupuesto. Pasa aunque el freno esté
	// activo o no haya tope, y no puede tener costo (DECISIONES.md #27).
	ReducesSpend bool
}

// uncountedCost es lo que seguro suma el cambio. Con Holds puede estar ya
// reservado: el monto lo decide ClaimExecution, bajo bloqueo.
func (c Change) uncountedCost() domain.Money {
	if len(c.Holds) > 0 {
		return domain.Money{}
	}
	return c.Cost
}

// Guards agrupa los frenos con sus dependencias.
type Guards struct {
	d   Deps
	loc *time.Location
	now func() time.Time
}

// New construye los frenos. loc es la zona horaria de la cuenta: define qué
// "día" corresponde al tope de gasto.
func New(d Deps, loc *time.Location, now func() time.Time) *Guards {
	return &Guards{d: d, loc: loc, now: now}
}

// Authorize aplica todos los frenos y, si pasan, reserva la ejecución de forma
// atómica (la recomendación pasa a executed y el costo se suma al gasto del
// día). Una aprobación autoriza una sola ejecución. Si después Meta rechaza el
// cambio, hay que llamar a Release.
func (g *Guards) Authorize(ctx context.Context, recommendationID int64, c Change) (registry.Recommendation, error) {
	if c.Cost.Cents < 0 {
		return registry.Recommendation{}, registry.ErrInvalidCost
	}
	if len(c.Holds) > 0 && domain.TotalHeld(c.Holds) != c.Cost {
		return registry.Recommendation{}, fmt.Errorf("%w: el costo no es la suma de los presupuestos que se activan", registry.ErrInvalidCost)
	}
	if c.ReducesSpend && c.Cost.Cents != 0 {
		return registry.Recommendation{}, fmt.Errorf("%w: un cambio que baja el gasto no puede sumar costo", registry.ErrInvalidCost)
	}
	rec, err := g.RequireApproved(ctx, recommendationID)
	if err != nil {
		return registry.Recommendation{}, err
	}
	if err := g.RequireMatch(rec, c); err != nil {
		return registry.Recommendation{}, err
	}
	if err := g.RequireSingleVariable(rec, c); err != nil {
		return registry.Recommendation{}, err
	}
	if c.ReducesSpend {
		if err := g.d.Claimer.ClaimReduction(ctx, rec.ID); err != nil {
			return registry.Recommendation{}, err
		}
		return rec, nil
	}
	if err := g.RequireUnderCap(ctx, c.uncountedCost()); err != nil {
		return registry.Recommendation{}, err
	}
	if c.ProductID != "" {
		if err := g.RequireStock(ctx, c.ProductID); err != nil {
			return registry.Recommendation{}, err
		}
	}
	// Recién acá se consume la aprobación; la transacción vuelve a verificar
	// estado y tope, por si algo cambió desde las lecturas de arriba.
	if err := g.d.Claimer.ClaimExecution(ctx, rec.ID, g.today(), c.Cost, c.Holds...); err != nil {
		return registry.Recommendation{}, err
	}
	return rec, nil
}

// Release deshace la reserva de una ejecución que Meta rechazó.
func (g *Guards) Release(ctx context.Context, rec registry.Recommendation, cost domain.Money) error {
	return g.d.Claimer.ReleaseExecution(ctx, rec.ID, g.today(), cost)
}

// RequireApproved devuelve la recomendación si existe, está aprobada y la
// aprobación no venció.
func (g *Guards) RequireApproved(ctx context.Context, id int64) (registry.Recommendation, error) {
	if id <= 0 {
		return registry.Recommendation{}, fmt.Errorf("%w: falta recommendation_id", registry.ErrNotApproved)
	}
	rec, err := g.d.Recs.GetRecommendation(ctx, id)
	if err != nil {
		if domain.KindOf(err) == domain.KindNotFound {
			return registry.Recommendation{}, fmt.Errorf("%w: no existe la recomendación %d", registry.ErrNotApproved, id)
		}
		return registry.Recommendation{}, err
	}
	if rec.Status != registry.StatusApproved || rec.ApprovedAt == nil {
		return registry.Recommendation{}, fmt.Errorf("%w: la recomendación %d está en estado %s", registry.ErrNotApproved, id, rec.Status)
	}
	if g.now().Sub(*rec.ApprovedAt) >= MaxApprovalAge {
		return registry.Recommendation{}, fmt.Errorf("%w: aprobada el %s", registry.ErrApprovalExpired, rec.ApprovedAt.In(g.loc).Format(time.DateTime))
	}
	return rec, nil
}

// RequireMatch verifica que el cambio sea exactamente el aprobado: mismo
// objeto, mismo tipo, mismo valor y un costo que no supere el estimado.
func (g *Guards) RequireMatch(rec registry.Recommendation, c Change) error {
	if rec.TargetID != c.TargetID || rec.Type != c.Type {
		return fmt.Errorf("%w: aprobada %s sobre %s, pedida %s sobre %s",
			registry.ErrChangeMismatch, rec.Type, rec.TargetID, c.Type, c.TargetID)
	}
	mainValue, err := registry.CanonicalMainValue(c.Type, c.MainValue)
	if err != nil || registry.Fingerprint(c.Type, c.TargetID, mainValue) != rec.Fingerprint {
		return fmt.Errorf("%w: el valor %q no es el aprobado", registry.ErrChangeMismatch, c.MainValue)
	}
	if c.Cost.Cents > 0 && (rec.CostEstimate == nil || c.Cost.Cents > rec.CostEstimate.Cents) {
		return fmt.Errorf("%w: el cambio cuesta %.2f y lo aprobado es %s", registry.ErrChangeMismatch, c.Cost.Pesos(), describeCost(rec.CostEstimate))
	}
	return nil
}

func describeCost(m *domain.Money) string {
	if m == nil {
		return "sin costo"
	}
	return fmt.Sprintf("%.2f", m.Pesos())
}

// RequireSingleVariable verifica que el cambio modifique una sola variable y
// que sea la declarada en la recomendación.
func (g *Guards) RequireSingleVariable(rec registry.Recommendation, c Change) error {
	distinct := map[registry.Variable]bool{}
	for _, v := range c.Variables {
		distinct[v] = true
	}
	if len(distinct) > 1 {
		return fmt.Errorf("%w: %v", registry.ErrMultipleVariables, c.Variables)
	}
	if !distinct[rec.Variable] {
		return fmt.Errorf("%w: la recomendación cambia %s y el pedido %v", registry.ErrChangeMismatch, rec.Variable, c.Variables)
	}
	return nil
}

// RequireUnderCap verifica el tope de gasto del día y el freno de emergencia.
func (g *Guards) RequireUnderCap(ctx context.Context, cost domain.Money) error {
	if cost.Cents < 0 {
		return registry.ErrInvalidCost
	}
	date := g.today()
	sg, found, err := g.d.Spend.EnsureSpendGuard(ctx, date)
	if err != nil {
		return fmt.Errorf("no se pudo leer el tope de gasto del %s: %w", date, err)
	}
	if !found {
		return fmt.Errorf("%w: %s", registry.ErrDailyCapMissing, date)
	}
	return sg.Check(cost)
}

// RequireStock verifica que el producto tenga stock en la tienda.
func (g *Guards) RequireStock(ctx context.Context, productID string) error {
	ok, err := g.d.Stock.InStock(ctx, productID)
	if err != nil {
		return fmt.Errorf("no se pudo consultar el stock de %s: %w", productID, err)
	}
	if !ok {
		return fmt.Errorf("%w: producto %s", registry.ErrOutOfStock, productID)
	}
	return nil
}

// LogExecution registra la llamada, haya salido bien o mal. Si el registro
// falla, lo deja en el log del servidor: nunca se pierde en silencio.
func (g *Guards) LogExecution(ctx context.Context, recommendationID *int64, tool string, params, result any, callErr error) {
	e := registry.Execution{
		RecommendationID: recommendationID,
		ExecutedAt:       g.now(),
		Tool:             tool,
		Params:           toJSON(params),
	}
	if result != nil {
		e.Result = toJSON(result)
	}
	if callErr != nil {
		e.Error = callErr.Error()
	}
	if err := g.d.Log.LogExecution(ctx, e); err != nil {
		slog.Error("no se pudo registrar la ejecución", "tool", tool, "error", err, "call_error", e.Error)
	}
}

func (g *Guards) today() string { return g.now().In(g.loc).Format(time.DateOnly) }

func toJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		b, _ = json.Marshal(map[string]string{"marshal_error": err.Error()})
	}
	return b
}
