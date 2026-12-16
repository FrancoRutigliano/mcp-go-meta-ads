package recoveryapp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// ActionApproveRecoveryBatch es la acción que verifica el código de un lote.
const ActionApproveRecoveryBatch = "approve_recovery_batch"

// MaxBatchSize acota cuántos mails aprueba un solo código.
const MaxBatchSize = 50

var (
	// ErrEmptyBatch: no se eligió ningún mail.
	ErrEmptyBatch = errors.New("no elegiste ningún mail para aprobar")
	// ErrBatchTooLarge: más mails de los que aprueba un código.
	ErrBatchTooLarge = fmt.Errorf("un lote aprueba hasta %d mails", MaxBatchSize)
	// ErrNoPending: no hay mails para armar un lote.
	ErrNoPending = errors.New("no hay mails de recuperación esperando aprobación: proponé alguno antes")
	// ErrNotInBatch: el mail no está pendiente o no es de este lote.
	ErrNotInBatch = errors.New("uno de los mails ya no espera aprobación o no es de este lote: recargá la página")
)

// BatchItem es lo que pasó con un mail del lote.
type BatchItem struct {
	Email recovery.Email
	Err   string // error que no quedó guardado en el mail, si hubo
}

// OpenBatch arma un lote con todo lo pendiente hasta ahora. El link guarda el
// corte en segundos, así que va al comienzo del segundo siguiente: entra todo
// lo propuesto hasta este segundo y nada de lo que se proponga después.
func (s *Service) OpenBatch(ctx context.Context) (time.Time, []recovery.Email, error) {
	cutoff := s.now().UTC().Truncate(time.Second).Add(time.Second)
	emails, err := s.PendingBatch(ctx, cutoff)
	if err != nil {
		return time.Time{}, nil, err
	}
	if len(emails) == 0 {
		return time.Time{}, nil, invalid("recoveryapp.OpenBatch", ErrNoPending)
	}
	return cutoff, emails, nil
}

// PendingBatch son los mails pendientes y sin vencer propuestos antes de cutoff,
// del más viejo al más nuevo (DECISIONES.md #54).
func (s *Service) PendingBatch(ctx context.Context, cutoff time.Time) ([]recovery.Email, error) {
	all, err := s.store.PendingRecoveryEmails(ctx, cutoff, MaxBatchSize)
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := make([]recovery.Email, 0, len(all))
	for _, e := range all {
		if !e.Expired(now) {
			out = append(out, e)
		}
	}
	return out, nil
}

// ApproveBatch verifica un solo código y manda los mails elegidos del lote.
// Todo lo que puede frenar el lote (mails que ya no están, el tope diario) se
// revisa antes de gastar el código. Cada mail pasa por el mismo envío que uno
// suelto: se vuelve a leer el carrito, la baja y el cupón.
func (s *Service) ApproveBatch(ctx context.Context, cutoff time.Time, ids []int64, proof string) ([]BatchItem, error) {
	const op = "recoveryapp.ApproveBatch"
	emails, err := s.batchEmails(ctx, op, cutoff, ids)
	if err != nil {
		return nil, err
	}
	if err := s.checkBatchCap(ctx, op, len(emails)); err != nil {
		return nil, err
	}
	identity, err := s.verifier.Verify(ctx, registryapp.ApprovalRequest{
		Action: ActionApproveRecoveryBatch, SubjectID: cutoff.Unix(), ApprovedBy: "página de aprobación", Proof: proof})
	if err != nil {
		return nil, err
	}
	if identity == "" {
		return nil, registryapp.ErrApprovalUnverified
	}
	// Con el código ya gastado, el lote sigue aunque Franco cierre la página.
	ctx = context.WithoutCancel(ctx)
	at := s.now()
	out := make([]BatchItem, 0, len(emails))
	for _, e := range emails {
		e.ApprovedBy, e.ApprovedAt = identity, &at
		done, err := s.send(ctx, e)
		item := BatchItem{Email: done}
		if err != nil {
			item.Err = err.Error()
		}
		out = append(out, item)
	}
	return out, nil
}

// batchEmails devuelve los mails elegidos, en el orden del lote, sin repetir.
func (s *Service) batchEmails(ctx context.Context, op string, cutoff time.Time, ids []int64) ([]recovery.Email, error) {
	chosen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		chosen[id] = true
	}
	switch {
	case len(chosen) == 0:
		return nil, invalid(op, ErrEmptyBatch)
	case len(chosen) > MaxBatchSize:
		return nil, invalid(op, ErrBatchTooLarge)
	}
	pending, err := s.PendingBatch(ctx, cutoff)
	if err != nil {
		return nil, err
	}
	out := make([]recovery.Email, 0, len(chosen))
	for _, e := range pending {
		if chosen[e.ID] {
			out = append(out, e)
		}
	}
	if len(out) != len(chosen) {
		return nil, invalid(op, ErrNotInBatch)
	}
	return out, nil
}

// checkBatchCap rechaza el lote entero si no entra en el tope de hoy.
func (s *Service) checkBatchCap(ctx context.Context, op string, n int) error {
	sent, err := s.store.CountRecoveryAttemptsSince(ctx, s.startOfDay())
	if err != nil {
		return err
	}
	if left := s.cfg.DailyCap - sent; n > left {
		return invalid(op, fmt.Errorf("%w (%d por día): hoy quedan %d, destildá %d", recovery.ErrDailyCapReached,
			s.cfg.DailyCap, max(left, 0), n-max(left, 0)))
	}
	return nil
}
