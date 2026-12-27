package domain

import (
	"errors"
	"fmt"
	"time"
)

// Errores del ciclo de vida de una propuesta. Se distinguen del resto para poder
// darle a la usuaria un mensaje preciso: "se venció, pedila de nuevo" no es lo
// mismo que "no encontré la campaña", y confundirlos la manda a buscar el
// problema al lugar equivocado.
var (
	ErrProposalNotFound = errors.New("propuesta inexistente")
	ErrProposalExpired  = errors.New("propuesta vencida")
	// ErrCampaignAlreadyInState: se pidió pausar algo ya pausado (o activar algo
	// ya activo). No es un error de datos: no hay nada que hacer.
	ErrCampaignAlreadyInState = errors.New("la campaña ya está en ese estado")
	// ErrAlreadyInState: lo mismo para un conjunto o un anuncio.
	ErrAlreadyInState = errors.New("ya está en ese estado")
	// ErrParentPaused: ya está activo, pero no entrega porque su conjunto o su
	// campaña están pausados.
	ErrParentPaused = errors.New("ya está activo, pero su conjunto o su campaña están pausados")
	// ErrWrongEntity: el id no es del tipo pedido (un conjunto donde se
	// esperaba un anuncio, o al revés).
	ErrWrongEntity = errors.New("ese id no corresponde a lo pedido")
	// ErrNotEditable: el conjunto o anuncio está archivado o eliminado.
	ErrNotEditable = errors.New("está archivado o eliminado y no admite cambios")
	// ErrStatusDrifted: el estado cambió entre el propose y el confirm.
	ErrStatusDrifted = errors.New("el estado cambió desde que se armó la propuesta")
	// ErrNoAudienceSource: la cuenta no tiene el píxel o la cuenta de
	// Instagram que necesita el público.
	ErrNoAudienceSource = errors.New("la cuenta no tiene la fuente que necesita ese público")
	// ErrAmbiguousAudienceSource: hay más de un píxel o cuenta de Instagram y
	// no se elige uno a ciegas.
	ErrAmbiguousAudienceSource = errors.New("la cuenta tiene más de una fuente posible para ese público")
	// ErrBadLookalikeOrigin: el origen de un similar no es un público
	// personalizado de esta cuenta listo para usar.
	ErrBadLookalikeOrigin = errors.New("el público de origen no sirve para un similar")
	// ErrAudienceSourceDrifted: la fuente cambió entre el propose y el confirm.
	ErrAudienceSourceDrifted = errors.New("la fuente del público cambió desde que se armó la propuesta")
	// ErrTargetingUnchanged: lo pedido ya es la segmentación actual.
	ErrTargetingUnchanged = errors.New("la segmentación ya es esa")
	// ErrTargetingDrifted: esa parte de la segmentación cambió entre el
	// propose y el confirm.
	ErrTargetingDrifted = errors.New("la segmentación cambió desde que se armó la propuesta")
	// ErrBadTargetingAudience: un público a incluir o excluir no es de la
	// cuenta, es un guardado o Meta no lo puede usar.
	ErrBadTargetingAudience = errors.New("ese público no se puede usar en la segmentación")
	// ErrSameDestination: se pidió copiar un anuncio al mismo conjunto donde
	// ya está; la copia no probaría nada distinto.
	ErrSameDestination = errors.New("el destino es el mismo conjunto donde ya está el anuncio")
	// ErrDuplicateDrifted: lo que se copia cambió de lugar entre el propose y
	// el confirm.
	ErrDuplicateDrifted = errors.New("lo que se copia cambió de conjunto o de campaña desde que se armó la propuesta")
	// ErrCopyUncertain: Meta no confirmó la copia y no se sabe si la hizo;
	// reintentar a ciegas podría dejar dos copias.
	ErrCopyUncertain = errors.New("no se sabe si Meta hizo la copia")
	// ErrCopyPartial: se copió el conjunto pero faltan anuncios.
	ErrCopyPartial = errors.New("la copia quedó a medias")
	// ErrInstagramPostNotCopyable: el anuncio es un post promocionado desde
	// Instagram y guarda un id viejo del post que Meta ya no resuelve.
	ErrInstagramPostNotCopyable = errors.New("meta no puede copiar ese post de Instagram promocionado")
	// ErrAppInDevelopmentMode: la app de Meta del token está en modo
	// desarrollo y Meta no deja crear anuncios con ella.
	ErrAppInDevelopmentMode = errors.New("la app de Meta está en modo desarrollo: no puede crear anuncios")
)

// ProposalKind identifica el tipo de cambio propuesto.
type ProposalKind string

const (
	// ProposalCampaignStatus: pausar o activar una campaña.
	ProposalCampaignStatus ProposalKind = "campaign_status"
	// ProposalBudget: cambiar el monto de presupuesto de una campaña o de un
	// conjunto de anuncios.
	ProposalBudget ProposalKind = "budget"
	// ProposalAdSetStatus: pausar o activar un conjunto de anuncios.
	ProposalAdSetStatus ProposalKind = "adset_status"
	// ProposalAdStatus: pausar o activar un anuncio.
	ProposalAdStatus ProposalKind = "ad_status"
	// ProposalNewAudience: crear un público personalizado o similar.
	ProposalNewAudience ProposalKind = "new_audience"
	// ProposalTargeting: cambiar una dimensión de la segmentación de un conjunto.
	ProposalTargeting ProposalKind = "targeting"
	// ProposalDuplicate: copiar un anuncio a otro conjunto, o un conjunto con
	// sus anuncios a una campaña. La copia nace pausada.
	ProposalDuplicate ProposalKind = "duplicate"
	// ProposalNewCampaign: crear una campaña de ventas con su conjunto. Las dos
	// nacen pausadas (DECISIONES.md #43).
	ProposalNewCampaign ProposalKind = "new_campaign"
	// ProposalCopyChange: cambiar el texto principal o el título de un
	// anuncio, con un creativo nuevo (DECISIONES.md #45).
	ProposalCopyChange ProposalKind = "copy_change"
	// ProposalNewAd: crear un anuncio en un conjunto con un archivo del bucket
	// o la foto del producto. Nace pausado (DECISIONES.md #49).
	ProposalNewAd ProposalKind = "new_ad"
)

// IsStatusChange indica si la propuesta pausa o activa algo (campaña,
// conjunto o anuncio).
func (k ProposalKind) IsStatusChange() bool {
	return k == ProposalCampaignStatus || k == ProposalAdSetStatus || k == ProposalAdStatus
}

// BudgetDelta es el cambio de presupuesto calculado, con los montos tipados. Se
// guarda aparte de los campos Before/After (que son de presentación) porque el
// confirm necesita comparar el valor numérico para detectar deriva.
type BudgetDelta struct {
	Type   BudgetType
	Before Money
	After  Money
}

// CampaignAction es la acción pedida sobre una campaña.
type CampaignAction string

const (
	ActionPause    CampaignAction = "pause"
	ActionActivate CampaignAction = "activate"
)

// Valid indica si la acción está soportada.
func (a CampaignAction) Valid() bool {
	return a == ActionPause || a == ActionActivate
}

// TargetStatus es el estado resultante de aplicar la acción.
func (a CampaignAction) TargetStatus() CampaignStatus {
	if a == ActionActivate {
		return CampaignActive
	}
	return CampaignPaused
}

// Proposal es un cambio de escritura calculado pero NO aplicado (Principio II:
// propose es de sólo lectura). El confirm posterior lo ejecuta por su ID.
type Proposal struct {
	ID           string
	Kind         ProposalKind
	CampaignID   string
	CampaignName string
	Field        string // qué cambia, legible (ej: "estado")
	Before       string // valor actual
	After        string // valor propuesto
	CreatedAt    time.Time
	ExpiresAt    time.Time

	// Campos de la feature 010. Son opcionales: las propuestas de estado los
	// dejan en su valor cero y no cambian de forma.
	Level      BudgetLevel  // dónde se aplica: campaña o conjunto de anuncios
	EntityID   string       // id de la entidad afectada (== CampaignID si Level es campaña)
	EntityName string       // nombre de la entidad afectada
	Budget     *BudgetDelta // nil salvo que Kind sea ProposalBudget
	Active     bool         // la entidad está activa: el cambio genera gasto ya (FR-004)

	// DailyCost es lo que puede gastar por día una activación: la suma de
	// Holds. nil si no se puede saber (DECISIONES.md #26).
	DailyCost *Money
	// Holds son los presupuestos que pone a gastar una activación, cada uno
	// con el conjunto o la campaña que lo administra (DECISIONES.md #66).
	Holds []BudgetHold

	// Audience es el público a crear; nil salvo que Kind sea ProposalNewAudience.
	Audience *AudienceDraft
	// Targeting es el cambio de segmentación; nil salvo que Kind sea
	// ProposalTargeting.
	Targeting *TargetingDraft
	// Duplicate es la copia a crear; nil salvo que Kind sea ProposalDuplicate.
	Duplicate *DuplicateDraft
	// NewCampaign es la campaña a crear; nil salvo que Kind sea
	// ProposalNewCampaign.
	NewCampaign *CampaignDraft
	// CopyChange es el texto nuevo; nil salvo que Kind sea ProposalCopyChange.
	CopyChange *CopyDraft
	// NewAd es el anuncio a crear; nil salvo que Kind sea ProposalNewAd.
	NewAd *NewAdDraft
	// ResultID es el id que devolvió Meta al crear algo (sólo al confirmar).
	ResultID string
	// ResultAdSetID es el conjunto creado con una campaña nueva.
	ResultAdSetID string
}

// TargetingDraft es el cambio de segmentación que se aplica al confirmar.
type TargetingDraft struct {
	Change TargetingChange
	// Suggestion: con Advantage+ audiencia, la edad y el sexo son sugerencias.
	Suggestion bool
	// AccountID es la cuenta, para volver a verificar los públicos al confirmar.
	AccountID string
	// AudienceNames son los nombres de los públicos incluidos o excluidos.
	AudienceNames map[string]string
	// LocationBefore es toda la ubicación al proponer; si la propuesta cambia
	// la ubicación y esto cambió, no se aplica.
	LocationBefore string
	// ReplacedLocations son las ubicaciones que el MCP no edita (radio,
	// códigos postales) y que el cambio de ubicación reemplaza.
	ReplacedLocations []string
}

// DuplicateDraft es la copia que se crea al confirmar. Level es LevelAd
// (anuncio a otro conjunto) o LevelAdSet (conjunto con sus anuncios a una
// campaña).
type DuplicateDraft struct {
	Level BudgetLevel
	// SourceParentID es donde está hoy lo que se copia: el conjunto del
	// anuncio o la campaña del conjunto.
	SourceParentID string
	DestID         string
	DestName       string
	// AdIDs son los anuncios del conjunto que se copian con él (sin los
	// archivados ni eliminados). Sólo para copias de conjunto.
	AdIDs []string
}

// CopyPartialError: el conjunto se copió pero no todos sus anuncios. Lo
// copiado quedó pausado; Missing se puede copiar después anuncio por anuncio.
type CopyPartialError struct {
	AdSetID string   // el conjunto nuevo
	Copied  []string // anuncios del original que ya se copiaron
	Missing []string // anuncios del original que faltan
	Cause   error    // por qué falló el primero de los que faltan
	// Uncertain: Meta no confirmó la copia del primero de Missing y puede
	// que la haya hecho; hay que revisarlo antes de repetirlo.
	Uncertain bool
}

func (e *CopyPartialError) Error() string {
	return fmt.Sprintf("copia parcial: conjunto %s con %d de %d anuncios: %v",
		e.AdSetID, len(e.Copied), len(e.Copied)+len(e.Missing), e.Cause)
}

// Unwrap expone ErrCopyPartial y el motivo, para que errors.Is llegue a los dos.
func (e *CopyPartialError) Unwrap() []error { return []error{ErrCopyPartial, e.Cause} }

// AudienceDraft es el público que se crea al confirmar: la especificación
// aprobada, el nombre y la fuente que se leyó en Meta al proponer.
type AudienceDraft struct {
	Spec       AudienceSpec
	Name       string
	SourceID   string // píxel, cuenta de Instagram o público de origen
	SourceName string // nombre del público de origen (similares)
}

// TargetID devuelve el id de la entidad sobre la que se aplica el cambio.
// Para las propuestas de estado (009) siempre es la campaña.
func (p Proposal) TargetID() string {
	if p.EntityID != "" {
		return p.EntityID
	}
	return p.CampaignID
}

// Expired indica si la propuesta ya venció (no puede confirmarse).
func (p Proposal) Expired(now time.Time) bool {
	return now.After(p.ExpiresAt)
}
