package recoveryapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// batchRig tiene tres carritos con su mail pendiente y tope diario de 5.
func batchRig(t *testing.T) (rig, []int64) {
	t.Helper()
	r := newRig(t)
	r.store.quota = recoveryQuota(5)
	var ids []int64
	for _, cart := range []int64{7, 8, 9} {
		r.carts.carts[cart] = openCart(cart, now.Add(-2*time.Hour))
		d := draft()
		d.CheckoutID = cart
		e, err := r.svc.Propose(context.Background(), d)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, e.ID)
	}
	return r, ids
}

func TestPendingBatch_ListsPendingUpToTheCutoff(t *testing.T) {
	r, ids := batchRig(t)
	late := r.store.emails[ids[2]]
	late.CreatedAt = now.Add(time.Minute)
	r.store.emails[ids[2]] = late

	got, err := r.svc.PendingBatch(context.Background(), now.Add(time.Second))

	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != ids[0] || got[1].ID != ids[1] {
		t.Fatalf("lote = %+v", got)
	}
}

func TestPendingBatch_LeavesOutExpiredProposals(t *testing.T) {
	r, ids := batchRig(t)
	old := r.store.emails[ids[0]]
	old.CreatedAt = now.Add(-recovery.ApprovalTTL - time.Minute)
	r.store.emails[ids[0]] = old

	got, _ := r.svc.PendingBatch(context.Background(), now.Add(time.Second))

	if len(got) != 2 {
		t.Fatalf("incluyó un mail vencido: %+v", got)
	}
}

func TestApproveBatch_OneCodeSendsEverySelectedEmail(t *testing.T) {
	r, ids := batchRig(t)

	got, err := r.svc.ApproveBatch(context.Background(), cut, ids[:2], "123456")

	if err != nil {
		t.Fatal(err)
	}
	if r.verifier.calls != 1 || r.verifier.actions[0] != ActionApproveRecoveryBatch {
		t.Fatalf("verificaciones = %d %v, quiero una sola de lote", r.verifier.calls, r.verifier.actions)
	}
	if len(got) != 2 || len(r.mailer.sent) != 2 {
		t.Fatalf("resultado = %+v, enviados = %d", got, len(r.mailer.sent))
	}
	for _, item := range got {
		if item.Email.Status != recovery.StatusSent || item.Email.ApprovedBy == "" || item.Err != "" {
			t.Errorf("mail %d = %+v", item.Email.ID, item)
		}
	}
	if r.store.emails[ids[2]].Status != recovery.StatusPending {
		t.Error("mandó un mail que no estaba elegido")
	}
}

func TestApproveBatch_RefusesBeforeSpendingTheCode(t *testing.T) {
	cases := map[string]func(r rig, ids []int64) []int64{
		"vacío":           func(rig, []int64) []int64 { return nil },
		"no es del lote":  func(_ rig, ids []int64) []int64 { return append(ids[:1:1], 999) },
		"pasa el tope":    func(r rig, ids []int64) []int64 { r.store.quota = recoveryQuota(2); return ids },
		"ya no pendiente": func(r rig, ids []int64) []int64 { markSent(r, ids[0]); return ids },
	}
	for name, pick := range cases {
		t.Run(name, func(t *testing.T) {
			r, ids := batchRig(t)

			_, err := r.svc.ApproveBatch(context.Background(), cut, pick(r, ids), "123456")

			if domain.KindOf(err) != domain.KindInvalidInput {
				t.Fatalf("err = %v, quiero entrada inválida", err)
			}
			if r.verifier.calls != 0 || len(r.mailer.sent) != 0 {
				t.Fatal("gastó el código o mandó algo")
			}
		})
	}
}

func TestApproveBatch_CapsTheBatchSize(t *testing.T) {
	r, _ := batchRig(t)
	ids := make([]int64, MaxBatchSize+1)
	for i := range ids {
		ids[i] = int64(i + 1)
	}

	_, err := r.svc.ApproveBatch(context.Background(), cut, ids, "123456")

	if !errors.Is(err, ErrBatchTooLarge) {
		t.Fatalf("err = %v, quiero ErrBatchTooLarge", err)
	}
}

func TestApproveBatch_WrongCodeSendsNothing(t *testing.T) {
	r, ids := batchRig(t)
	r.verifier.err = registryapp.ErrApprovalUnverified

	_, err := r.svc.ApproveBatch(context.Background(), cut, ids, "000000")

	if !errors.Is(err, registryapp.ErrApprovalUnverified) || len(r.mailer.sent) != 0 {
		t.Fatalf("err = %v, enviados = %d", err, len(r.mailer.sent))
	}
}

func TestApproveBatch_EachEmailKeepsItsOwnOutcome(t *testing.T) {
	r, ids := batchRig(t)
	done := now
	bought := openCart(8, now.Add(-2*time.Hour))
	bought.CompletedAt = &done
	r.carts.carts[8] = bought

	got, err := r.svc.ApproveBatch(context.Background(), cut, ids, "123456")

	if err != nil {
		t.Fatal(err)
	}
	status := map[int64]recovery.Status{}
	for _, item := range got {
		status[item.Email.CheckoutID] = item.Email.Status
	}
	if status[7] != recovery.StatusSent || status[8] != recovery.StatusSkipped || status[9] != recovery.StatusSent {
		t.Fatalf("estados = %v", status)
	}
}

func TestApproveBatch_IgnoresRepeatedIDs(t *testing.T) {
	r, ids := batchRig(t)

	got, err := r.svc.ApproveBatch(context.Background(), cut, []int64{ids[0], ids[0]}, "123456")

	if err != nil || len(got) != 1 || len(r.mailer.sent) != 1 {
		t.Fatalf("resultado = %+v, err = %v, enviados = %d", got, err, len(r.mailer.sent))
	}
}

// cut es el corte de un lote abierto en now.
var cut = now.Add(time.Second)

func markSent(r rig, id int64) {
	e := r.store.emails[id]
	r.store.emails[id] = e.WithStatus(recovery.StatusSent, "")
}

func TestOpenBatch_CutoffCoversEverythingProposedUntilNow(t *testing.T) {
	r, ids := batchRig(t)
	r.store.emails[ids[0]] = withCreated(r.store.emails[ids[0]], now.Add(500*time.Millisecond))

	cutoff, got, err := r.svc.OpenBatch(context.Background())

	if err != nil || len(got) != 3 || !cutoff.Equal(now.Add(time.Second)) {
		t.Fatalf("corte %v, lote %d, err %v", cutoff, len(got), err)
	}
}

func TestOpenBatch_EmptyIsAnError(t *testing.T) {
	_, _, err := newRig(t).svc.OpenBatch(context.Background())
	if !errors.Is(err, ErrNoPending) {
		t.Fatalf("err = %v, quiero ErrNoPending", err)
	}
}

func withCreated(e recovery.Email, at time.Time) recovery.Email {
	e.CreatedAt = at
	return e
}
