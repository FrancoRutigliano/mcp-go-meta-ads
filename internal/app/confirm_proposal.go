package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/guards"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// ConfirmProposal ejecuta una propuesta previamente generada (Principio II). Es
// el ÚNICO camino de escritura, y registra la acción en el log de auditoría
// (Principio IV).
type ConfirmProposal struct {
	store  ProposalStore
	gate   ExecutionGate // nil: registro apagado, se rechaza todo
	reader ports.MetaReader
	writer ports.MetaWriter
	now    func() time.Time
	audit  *slog.Logger
	// adSets serializa leer y reescribir la segmentación de un mismo conjunto
	// (Meta la reemplaza entera).
	adSets *keyedLock
	// newAds es lo que hace falta para crear anuncios; nil = no se crean.
	newAds *NewAdSetup
}

// NewConfirmProposal construye el caso de uso con reloj real. El reader se usa
// para releer el estado actual antes de escribir y detectar que la base cambió
// desde que se armó la propuesta.
func NewConfirmProposal(store ProposalStore, reader ports.MetaReader, writer ports.MetaWriter, gate ExecutionGate, audit *slog.Logger) *ConfirmProposal {
	return NewConfirmProposalWithClock(store, reader, writer, gate, audit, time.Now)
}

// NewConfirmProposalWithClock permite inyectar reloj (tests).
func NewConfirmProposalWithClock(store ProposalStore, reader ports.MetaReader, writer ports.MetaWriter, gate ExecutionGate, audit *slog.Logger, now func() time.Time) *ConfirmProposal {
	if audit == nil {
		audit = slog.Default()
	}
	return &ConfirmProposal{store: store, gate: gate, reader: reader, writer: writer, audit: audit, now: now, adSets: newKeyedLock()}
}

// Execute aplica la propuesta identificada por proposalID, sólo si la
// recomendación recommendationID está aprobada y el cambio es exactamente el
// aprobado (docs/ORQUESTACION.md, sección 5.2). Toda llamada queda en
// executions, salga bien o mal. confirmedBy queda en la auditoría.
func (uc *ConfirmProposal) Execute(ctx context.Context, proposalID string, recommendationID int64, confirmedBy string) (domain.Proposal, error) {
	const op = "app.ConfirmProposal"

	if proposalID == "" {
		return domain.Proposal{}, domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("falta el id de propuesta"))
	}
	if uc.gate == nil {
		return domain.Proposal{}, domain.NewError(domain.KindInvalidInput, op, ErrRegistryOff)
	}
	p, err := uc.loadProposal(proposalID)
	if err != nil {
		uc.gate.LogExecution(ctx, nil, confirmTool, map[string]any{"proposal_id": proposalID}, nil, err)
		return domain.Proposal{}, err
	}
	recID := &recommendationID
	if recommendationID <= 0 {
		err := domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("falta recommendation_id: todo cambio necesita una recomendación aprobada"))
		uc.gate.LogExecution(ctx, nil, confirmTool, map[string]any{"proposal_id": proposalID}, nil, err)
		return domain.Proposal{}, err
	}
	change, err := changeFor(p)
	if err != nil {
		uc.gate.LogExecution(ctx, recID, confirmTool, map[string]any{"proposal_id": proposalID}, nil, err)
		return domain.Proposal{}, err
	}
	params := executionParams(p, change)
	rec, err := uc.gate.Authorize(ctx, recommendationID, change)
	if err != nil {
		uc.gate.LogExecution(ctx, recID, confirmTool, params, nil, err)
		return domain.Proposal{}, err
	}
	made, err := uc.apply(ctx, p)
	if err != nil {
		return domain.Proposal{}, uc.afterFailure(ctx, rec, change, params, err)
	}
	p.ResultID, p.ResultAdSetID = made.ID, made.AdSetID

	// Consumo de un solo uso: no se puede re-confirmar.
	uc.store.Delete(p.ID)
	bg, cancel := detached(ctx)
	defer cancel()
	result := map[string]any{"applied": true}
	if made.ID != "" {
		result["created_id"] = made.ID
	}
	if made.AdSetID != "" {
		result["created_adset_id"] = made.AdSetID
	}
	uc.gate.LogExecution(bg, recID, confirmTool, params, result, nil)
	uc.auditApplied(p, recommendationID, confirmedBy)
	return p, nil
}

// afterFailure decide qué hacer con la reserva cuando apply falló. Sólo se
// deshace si es seguro que Meta no aplicó el cambio; ante un error ambiguo
// (timeout, caída) se conserva: es mejor contar de más que dejar pasar gasto.
func (uc *ConfirmProposal) afterFailure(ctx context.Context, rec registry.Recommendation, change guards.Change, params map[string]any, err error) error {
	bg, cancel := detached(ctx)
	defer cancel()
	recID := rec.ID
	if !definitelyNotApplied(err) {
		uc.audit.Error("confirm_action: no se sabe si Meta aplicó el cambio; la reserva de gasto se conserva",
			"recomendacion_id", rec.ID, "error", err)
		uc.gate.LogExecution(bg, &recID, confirmTool, params, partialResult(err), fmt.Errorf("resultado incierto, revisar en Meta: %w", err))
		return err
	}
	if relErr := uc.gate.Release(bg, rec, change.Cost); relErr != nil {
		err = fmt.Errorf("%w (además no se pudo deshacer la reserva: %v)", err, relErr)
	}
	uc.gate.LogExecution(bg, &recID, confirmTool, params, nil, err)
	return err
}

// partialResult deja en executions lo que sí se creó en una escritura a
// medias, para encontrarlo sin leer el texto del error.
func partialResult(err error) map[string]any {
	var cp *domain.CampaignPartialError
	if errors.As(err, &cp) {
		return map[string]any{"created_id": cp.CampaignID, "partial": true}
	}
	var dp *domain.CopyPartialError
	if errors.As(err, &dp) {
		return map[string]any{"created_id": dp.AdSetID, "partial": true}
	}
	return nil
}

// definitelyNotApplied: errores en los que el cambio seguro no ocurrió
// (deriva detectada antes de escribir, o Meta lo rechazó explícitamente).
func definitelyNotApplied(err error) bool {
	var nw notWrittenError
	if errors.As(err, &nw) {
		return true
	}
	switch domain.KindOf(err) {
	case domain.KindInvalidInput, domain.KindNotFound, domain.KindUnauthorized, domain.KindRateLimited:
		return true
	default:
		return false
	}
}

// notWrittenError marca un error de una lectura previa a la escritura: la
// escritura no llegó a mandarse, así que la reserva de gasto se puede liberar
// aunque la lectura haya fallado por una caída de Meta.
type notWrittenError struct{ err error }

func (e notWrittenError) Error() string { return e.err.Error() }
func (e notWrittenError) Unwrap() error { return e.err }

func notWritten(err error) error { return notWrittenError{err: err} }

// detached sigue registrando aunque quien llamó haya cortado la conexión.
func detached(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), detachedTimeout)
}

const detachedTimeout = 10 * time.Second

// checkActivationCost relee la campaña antes de activarla: si el presupuesto
// diario cambió desde la propuesta, gastaría distinto de lo aprobado.
func (uc *ConfirmProposal) checkActivationCost(ctx context.Context, p domain.Proposal) error {
	if domain.CampaignStatus(p.After) != domain.CampaignActive {
		return nil
	}
	campaign, err := uc.reader.GetCampaign(ctx, p.CampaignID)
	if err != nil {
		return notWritten(err)
	}
	now := activationCost(campaign, domain.ActionActivate)
	if now == nil || p.DailyCost == nil || now.Cents != p.DailyCost.Cents {
		return domain.NewError(domain.KindInvalidInput, "app.ConfirmProposal", domain.ErrBudgetDrifted)
	}
	return nil
}

// loadProposal devuelve la propuesta si existe y no venció.
func (uc *ConfirmProposal) loadProposal(proposalID string) (domain.Proposal, error) {
	const op = "app.ConfirmProposal"
	p, ok := uc.store.Get(proposalID)
	if !ok {
		return domain.Proposal{}, domain.NewError(domain.KindNotFound, op,
			fmt.Errorf("%w: %q", domain.ErrProposalNotFound, proposalID))
	}
	if p.Expired(uc.now()) {
		uc.store.Delete(p.ID)
		return domain.Proposal{}, domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("%w: %q", domain.ErrProposalExpired, proposalID))
	}
	return p, nil
}

// auditApplied deja la escritura en el log de auditoría (Principio IV).
func (uc *ConfirmProposal) auditApplied(p domain.Proposal, recommendationID int64, confirmedBy string) {
	if confirmedBy == "" {
		confirmedBy = "usuario MCP"
	}
	level := p.Level
	if level == "" {
		level = domain.LevelCampaign
	}
	uc.audit.Info("escritura confirmada",
		"accion", string(p.Kind),
		"nivel", string(level),
		"entidad_id", p.TargetID(),
		"campaña_id", p.CampaignID,
		"campaña", p.CampaignName,
		"campo", p.Field,
		"antes", p.Before,
		"despues", p.After,
		"confirmado_por", confirmedBy,
		"recomendacion_id", recommendationID,
		"propuesta_id", p.ID,
	)
}

// created es lo que creó una escritura en Meta: el id de lo nuevo (públicos,
// copias, campañas) y, para una campaña nueva, su conjunto.
type created struct {
	ID      string
	AdSetID string
}

// apply escribe en Meta. Devuelve lo que se creó, si se creó algo.
func (uc *ConfirmProposal) apply(ctx context.Context, p domain.Proposal) (created, error) {
	const op = "app.ConfirmProposal"

	switch p.Kind {
	case domain.ProposalCampaignStatus:
		if err := uc.checkActivationCost(ctx, p); err != nil {
			return created{}, err
		}
		return created{}, uc.writer.UpdateCampaignStatus(ctx, p.CampaignID, domain.CampaignStatus(p.After))
	case domain.ProposalBudget:
		return created{}, uc.applyBudget(ctx, p)
	case domain.ProposalAdSetStatus, domain.ProposalAdStatus:
		return created{}, uc.applyEntityStatus(ctx, p)
	case domain.ProposalNewAudience:
		id, err := uc.applyNewAudience(ctx, p)
		return created{ID: id}, err
	case domain.ProposalTargeting:
		return created{}, uc.applyTargeting(ctx, p)
	case domain.ProposalDuplicate:
		id, err := uc.applyDuplicate(ctx, p)
		return created{ID: id}, err
	case domain.ProposalNewCampaign:
		return uc.applyNewCampaign(ctx, p)
	case domain.ProposalCopyChange:
		id, err := uc.applyCopyChange(ctx, p)
		return created{ID: id}, err
	case domain.ProposalNewAd:
		id, err := uc.applyNewAd(ctx, p)
		return created{ID: id}, err
	default:
		return created{}, domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("tipo de propuesta no soportado: %q", p.Kind))
	}
}

// applyTargeting relee la segmentación y aplica el cambio sobre la actual, así
// no se pisa lo que otro cambió en otras partes. Si cambió esa misma parte, no
// se aplica.
func (uc *ConfirmProposal) applyTargeting(ctx context.Context, p domain.Proposal) error {
	const op = "app.ConfirmProposal"
	if p.Targeting == nil {
		return domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("la propuesta no trae el cambio de segmentación"))
	}
	change := p.Targeting.Change
	defer uc.adSets.Lock(p.TargetID())()
	set, err := uc.reader.GetAdSetTargeting(ctx, p.TargetID())
	if err != nil {
		return notWritten(err)
	}
	if set.Status == domain.CampaignArchived || set.Status == domain.CampaignDeleted {
		return domain.NewError(domain.KindInvalidInput, op, domain.ErrNotEditable)
	}
	if targetingDrifted(set.Targeting, p) {
		return domain.NewError(domain.KindInvalidInput, op, domain.ErrTargetingDrifted)
	}
	if _, err := checkTargetingAudiences(ctx, uc.reader, p.Targeting.AccountID, change); err != nil {
		if domain.KindOf(err) == domain.KindInvalidInput {
			return err
		}
		return notWritten(err)
	}
	next, err := set.Targeting.Apply(change)
	if err != nil {
		return domain.NewError(domain.KindInvalidInput, op, err)
	}
	return uc.writer.UpdateAdSetTargeting(ctx, set.ID, next)
}

// targetingDrifted: cambió esa parte, toda la ubicación (si el cambio es de
// ubicación) o si Advantage+ convierte el cambio en sugerencia (o al revés).
func targetingDrifted(now domain.Targeting, p domain.Proposal) bool {
	change := p.Targeting.Change
	return now.Current(change.Dimension) != p.Before ||
		change.IsSuggestionUnder(now) != p.Targeting.Suggestion ||
		(change.Dimension.IsLocation() && now.LocationFingerprint() != p.Targeting.LocationBefore)
}

// applyNewAudience relee la fuente antes de crear: si el píxel, la cuenta de
// Instagram o el público de origen ya no son los de la propuesta, no se crea.
func (uc *ConfirmProposal) applyNewAudience(ctx context.Context, p domain.Proposal) (string, error) {
	const op = "app.ConfirmProposal"
	if p.Audience == nil {
		return "", domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("la propuesta no trae el público"))
	}
	now, err := resolveAudienceSource(ctx, uc.reader, p.TargetID(), p.Audience.Spec)
	if err != nil {
		return "", notWritten(err)
	}
	if now.SourceID != p.Audience.SourceID {
		return "", domain.NewError(domain.KindInvalidInput, op, domain.ErrAudienceSourceDrifted)
	}
	return uc.writer.CreateCustomAudience(ctx, domain.NewAudience{
		Spec: p.Audience.Spec, Name: p.Audience.Name, SourceID: p.Audience.SourceID,
		Description: fmt.Sprintf("Creado por el MCP de Más Hats (%s)", p.Audience.Spec.Canonical()),
	})
}

// applyEntityStatus relee el conjunto o anuncio antes de escribir. Si alguien
// cambió su estado, o el presupuesto que se reservó al activar, desde que se
// armó la propuesta, no se aplica: lo aprobado ya no es lo que se haría.
func (uc *ConfirmProposal) applyEntityStatus(ctx context.Context, p domain.Proposal) error {
	const op = "app.ConfirmProposal"

	next := domain.CampaignStatus(p.After)
	t, err := loadStatusTarget(ctx, uc.reader, p.Kind, p.TargetID(), next == domain.CampaignActive)
	if err != nil {
		return notWritten(err)
	}
	if string(t.Status) != p.Before {
		return domain.NewError(domain.KindInvalidInput, op, domain.ErrStatusDrifted)
	}
	if next == domain.CampaignActive && !sameMoney(t.DailyCost, p.DailyCost) {
		return domain.NewError(domain.KindInvalidInput, op, domain.ErrBudgetDrifted)
	}
	if p.Kind == domain.ProposalAdSetStatus {
		return uc.writer.UpdateAdSetStatus(ctx, t.ID, next)
	}
	return uc.writer.UpdateAdStatus(ctx, t.ID, next)
}

func sameMoney(a, b *domain.Money) bool {
	return a != nil && b != nil && a.Cents == b.Cents
}

// applyBudget relee el presupuesto vigente antes de escribir. Si cambió desde
// que se armó la propuesta (por ejemplo, alguien lo tocó desde el Business
// Manager), no se aplica: el usuario aprobó un cambio sobre una base que ya no
// existe (FR-030, decisión D6 del plan).
func (uc *ConfirmProposal) applyBudget(ctx context.Context, p domain.Proposal) error {
	const op = "app.ConfirmProposal"

	if p.Budget == nil {
		return domain.NewError(domain.KindInvalidInput, op,
			fmt.Errorf("la propuesta de presupuesto no trae el cambio calculado"))
	}

	current, err := uc.currentBudget(ctx, p)
	if err != nil {
		return notWritten(err)
	}
	if current.Amount.Cents != p.Budget.Before.Cents || current.Type != p.Budget.Type {
		return domain.NewError(domain.KindInvalidInput, op, domain.ErrBudgetDrifted)
	}

	next := domain.Budget{Type: p.Budget.Type, Amount: p.Budget.After}

	// Se escribe sólo sobre la entidad de la propuesta: un cambio en un conjunto
	// no toca a los demás conjuntos de la campaña (FR-031).
	if p.Level == domain.LevelAdSet {
		return uc.writer.UpdateAdSetBudget(ctx, p.TargetID(), next)
	}
	return uc.writer.UpdateCampaignBudget(ctx, p.TargetID(), next)
}

// currentBudget lee el presupuesto vigente de la entidad afectada.
func (uc *ConfirmProposal) currentBudget(ctx context.Context, p domain.Proposal) (domain.Budget, error) {
	const op = "app.ConfirmProposal"

	if p.Level == domain.LevelAdSet {
		set, err := uc.reader.GetAdSet(ctx, p.TargetID())
		if err != nil {
			return domain.Budget{}, err
		}
		if !set.ManagesOwnBudget() {
			// El presupuesto se movió de nivel entre el propose y el confirm.
			return domain.Budget{}, domain.NewError(domain.KindInvalidInput, op, domain.ErrBudgetDrifted)
		}
		return *set.Budget, nil
	}

	campaign, err := uc.reader.GetCampaign(ctx, p.CampaignID)
	if err != nil {
		return domain.Budget{}, err
	}
	if !campaign.ManagesOwnBudget() {
		return domain.Budget{}, domain.NewError(domain.KindInvalidInput, op, domain.ErrBudgetDrifted)
	}
	return *campaign.Budget, nil
}
