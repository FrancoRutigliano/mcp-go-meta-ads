package creative

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Status es el estado de un pedido de borrado.
type Status string

const (
	StatusPending Status = "pending" // espera el código de Franco
	StatusDeleted Status = "deleted" // se borró del bucket
	StatusFailed  Status = "failed"  // el bucket no lo borró
	StatusExpired Status = "expired" // nadie lo aprobó a tiempo
)

const (
	// ApprovalTTL es lo que dura un pedido sin aprobar, igual que el link.
	ApprovalTTL = 48 * time.Hour
	// MaxReasonLength acota el motivo que escribe Duet.
	MaxReasonLength = 500
)

var (
	// ErrAlreadyProposed: el archivo ya tiene un borrado pendiente.
	ErrAlreadyProposed = errors.New("ese archivo ya tiene un borrado esperando aprobación")
	// ErrInUse: lo usa un anuncio activo; no se borra.
	ErrInUse = errors.New("lo usa un anuncio activo: pausalo o cambiale el creativo antes de borrarlo")
	// ErrNotPending: el pedido ya se resolvió.
	ErrNotPending = errors.New("este borrado ya no espera aprobación")
	// ErrExpired: pasaron las 48 horas.
	ErrExpired = errors.New("el pedido venció: Duet tiene que proponerlo de nuevo")
	// ErrNoReason: falta el motivo.
	ErrNoReason = fmt.Errorf("falta el motivo (hasta %d caracteres)", MaxReasonLength)
)

// Deletion es el pedido de borrar un archivo del bucket.
type Deletion struct {
	ID         int64
	Key        string
	Size       int64
	Reason     string
	Status     Status
	Detail     string // por qué terminó así, si no se borró
	ProposedAt time.Time
	ApprovedBy string
	ApprovedAt *time.Time
	DeletedAt  *time.Time
}

// NewDeletion arma un pedido pendiente. Valida la clave y el motivo.
func NewDeletion(obj Object, reason string, at time.Time) (Deletion, error) {
	reason = strings.TrimSpace(reason)
	if err := ValidateKey(obj.Key); err != nil {
		return Deletion{}, err
	}
	if reason == "" || len([]rune(reason)) > MaxReasonLength {
		return Deletion{}, ErrNoReason
	}
	return Deletion{Key: obj.Key, Size: obj.Size, Reason: reason, Status: StatusPending, ProposedAt: at}, nil
}

// Expired dice si el pedido pendiente pasó las 48 horas.
func (d Deletion) Expired(now time.Time) bool {
	return d.Status == StatusPending && now.Sub(d.ProposedAt) > ApprovalTTL
}

// WithStatus devuelve una copia con el estado y el detalle nuevos.
func (d Deletion) WithStatus(s Status, detail string) Deletion {
	d.Status, d.Detail = s, detail
	return d
}

// AdUse es un anuncio que usa el archivo y su estado en Meta.
type AdUse struct {
	AdID   string
	Status string // estado configurado en Meta (ACTIVE, PAUSED…); "" si no se pudo leer
	Active bool   // configurado como activo: puede gastar
}

// ActiveAds son los anuncios activos de la lista.
func ActiveAds(uses []AdUse) []string {
	var out []string
	for _, u := range uses {
		if u.Active {
			out = append(out, u.AdID)
		}
	}
	return out
}
