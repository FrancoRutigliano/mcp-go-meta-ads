package registry

import (
	"fmt"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// AdState es el estado de un anuncio en el ciclo de la sección 7.
type AdState string

const (
	AdLearning   AdState = "learning"
	AdEvaluating AdState = "evaluating"
	AdWinner     AdState = "winner"
	AdAdjusting  AdState = "adjusting"
	AdReplace    AdState = "replace"
	AdPaused     AdState = "paused"
)

var validAdStates = map[AdState]bool{
	AdLearning: true, AdEvaluating: true, AdWinner: true,
	AdAdjusting: true, AdReplace: true, AdPaused: true,
}

// Valid indica si el estado está soportado.
func (s AdState) Valid() bool { return validAdStates[s] }

// AdStateRecord es el estado actual de un anuncio.
type AdStateRecord struct {
	AdID            string
	State           AdState
	Since           time.Time
	Reason          string
	SpendSinceState domain.Money
}

// AdStateChange es una entrada del historial de estados.
type AdStateChange struct {
	AdID      string
	From      *AdState
	To        AdState
	Reason    string
	ChangedAt time.Time
}

// ChangeAdState calcula el nuevo estado de un anuncio y su entrada de historial.
// current es nil si el anuncio no tenía estado.
func ChangeAdState(current *AdStateRecord, adID string, to AdState, reason string, now time.Time) (AdStateRecord, AdStateChange, error) {
	invalid := func(msg string) error { return fmt.Errorf("%w: %s", ErrInvalidAdState, msg) }
	adID = strings.TrimSpace(adID)
	switch {
	case adID == "":
		return AdStateRecord{}, AdStateChange{}, invalid("falta el id del anuncio")
	case !to.Valid():
		return AdStateRecord{}, AdStateChange{}, invalid(fmt.Sprintf("estado desconocido %q", to))
	case strings.TrimSpace(reason) == "":
		return AdStateRecord{}, AdStateChange{}, invalid("falta el motivo")
	case current != nil && current.AdID != adID:
		return AdStateRecord{}, AdStateChange{}, invalid("el estado actual es de otro anuncio")
	case current != nil && current.State == to:
		return AdStateRecord{}, AdStateChange{}, invalid(fmt.Sprintf("el anuncio ya está en %s", to))
	}
	var from *AdState
	if current != nil {
		s := current.State
		from = &s
	}
	reason = strings.TrimSpace(reason)
	rec := AdStateRecord{AdID: adID, State: to, Since: now, Reason: reason}
	change := AdStateChange{AdID: adID, From: from, To: to, Reason: reason, ChangedAt: now}
	return rec, change, nil
}
