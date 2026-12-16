package recoveryapp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// fakeCoupons es Tiendanube creando y borrando cupones. Un código tomado
// devuelve el 422 que da Tiendanube.
type fakeCoupons struct {
	taken     map[string]bool
	created   []recovery.Coupon
	deleted   []int64
	createErr error
	deleteErr error
	attempts  int
}

func newFakeCoupons() *fakeCoupons { return &fakeCoupons{taken: map[string]bool{}} }

func (f *fakeCoupons) CreateCoupon(_ context.Context, c recovery.Coupon) (int64, error) {
	f.attempts++
	if f.createErr != nil {
		return 0, f.createErr
	}
	if f.taken[c.Code] {
		return 0, domain.NewError(domain.KindInvalidInput, "fake",
			fmt.Errorf("%w: Tiendanube respondió 422: code: has already been taken", recovery.ErrCouponCodeRejected))
	}
	f.taken[c.Code] = true
	f.created = append(f.created, c)
	return int64(900 + len(f.created)), nil
}

func (f *fakeCoupons) DeleteCoupon(_ context.Context, id int64) error {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

// bigCartRig tiene un carrito de 150.000 pesos de María González: lleva cupón.
func bigCartRig(t *testing.T) rig {
	t.Helper()
	r := newRig(t)
	c := r.carts.carts[7]
	c.ContactName, c.Total = "María González", domain.Money{Cents: 150_000 * 100}
	r.carts.carts[7] = c
	return r
}

func (r rig) proposeWithCoupon(t *testing.T) recovery.Email {
	t.Helper()
	d := draft()
	d.CouponPercent = recovery.CouponPercent
	e, err := r.svc.Propose(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestPropose_CouponOnlyOnCartsOverTheLimit(t *testing.T) {
	r := newRig(t) // 29.900 pesos
	d := draft()
	d.CouponPercent = recovery.CouponPercent

	_, err := r.svc.Propose(context.Background(), d)

	if domain.KindOf(err) != domain.KindInvalidInput || !strings.Contains(err.Error(), "100.000 pesos") {
		t.Fatalf("err = %v", err)
	}
}

func TestPropose_CreatesNothingInTiendanube(t *testing.T) {
	r := bigCartRig(t)
	e := r.proposeWithCoupon(t)
	if len(r.coupons.created) != 0 || len(r.carts.coupons) != 0 || e.CouponPercent != 10 || e.CouponCodePreview() != "MARIA10" {
		t.Fatalf("mail = %+v, creados = %v", e, r.coupons.created)
	}
}

func TestApprove_CreatesAssignsAndShowsTheUniqueCoupon(t *testing.T) {
	r := bigCartRig(t)
	e := r.proposeWithCoupon(t)

	got, err := r.svc.Approve(context.Background(), e.ID, "123456")

	if err != nil || got.Status != recovery.StatusSent {
		t.Fatalf("mail = %+v, err = %v", got, err)
	}
	c := r.coupons.created[0]
	if c.Code != "MARIA10" || c.Percent != 10 || c.EndDate.Sub(c.StartDate).Hours() != 24*recovery.CouponValidDays {
		t.Fatalf("cupón = %+v", c)
	}
	if len(r.carts.coupons) != 1 || r.carts.coupons[0] != 901 || got.CouponID != 901 || got.CouponCode != "MARIA10" {
		t.Fatalf("asignados = %v, mail = %+v", r.carts.coupons, got)
	}
	if saved := r.store.emails[e.ID]; saved.CouponCode != "MARIA10" || saved.CouponID != 901 {
		t.Fatalf("guardado = %+v", saved)
	}
	sent := r.mailer.sent[0]
	if !strings.Contains(sent.HTML, "MARIA10") || !strings.Contains(sent.Text, "MARIA10") {
		t.Fatalf("el mail no muestra el código:\n%s", sent.Text)
	}
}

func TestApprove_TakenCodeFallsBackToTheInitial(t *testing.T) {
	r := bigCartRig(t)
	r.coupons.taken["MARIA10"] = true
	e := r.proposeWithCoupon(t)

	got, err := r.svc.Approve(context.Background(), e.ID, "123456")

	if err != nil || got.CouponCode != "MARIAG10" || !strings.Contains(r.mailer.sent[0].Text, "MARIAG10") {
		t.Fatalf("mail = %+v, err = %v", got, err)
	}
}

func TestApprove_EveryCodeTakenFailsWithoutSending(t *testing.T) {
	r := bigCartRig(t)
	for _, code := range recovery.CouponCodes("María González", 7, recovery.CouponPercent) {
		r.coupons.taken[code] = true
	}
	e := r.proposeWithCoupon(t)

	got, err := r.svc.Approve(context.Background(), e.ID, "123456")

	if err != nil || got.Status != recovery.StatusFailed || !strings.Contains(got.Detail, "already been taken") || len(r.mailer.sent) != 0 {
		t.Fatalf("mail = %+v, err = %v", got, err)
	}
}

func TestApprove_CreateErrorOtherThanTakenStopsAtOnce(t *testing.T) {
	r := bigCartRig(t)
	r.coupons.createErr = domain.NewError(domain.KindUnauthorized, "fake", errors.New("Missing required scope: write_coupons"))
	e := r.proposeWithCoupon(t)

	got, _ := r.svc.Approve(context.Background(), e.ID, "123456")

	if got.Status != recovery.StatusFailed || !strings.Contains(got.Detail, "write_coupons") || len(r.mailer.sent) != 0 {
		t.Fatalf("mail = %+v", got)
	}
}

func TestApprove_AssignFailureDeletesTheCouponAndAllowsAnotherProposal(t *testing.T) {
	r := bigCartRig(t)
	r.carts.couponErr = domain.NewError(domain.KindUnauthorized, "fake", errors.New("Missing required scope: write_orders"))
	e := r.proposeWithCoupon(t)

	got, err := r.svc.Approve(context.Background(), e.ID, "123456")

	if err != nil || got.Status != recovery.StatusFailed || !strings.Contains(got.Detail, "write_orders") || len(r.mailer.sent) != 0 {
		t.Fatalf("mail = %+v, err = %v", got, err)
	}
	if len(r.coupons.deleted) != 1 || r.coupons.deleted[0] != 901 {
		t.Fatalf("borrados = %v", r.coupons.deleted)
	}
	if _, err := r.svc.Propose(context.Background(), draft()); err != nil {
		t.Fatalf("se puede volver a proponer: %v", err)
	}
}

func TestApprove_DeleteFailureIsInTheDetail(t *testing.T) {
	r := bigCartRig(t)
	r.carts.couponErr = errors.New("se cortó")
	r.coupons.deleteErr = errors.New("tampoco")
	e := r.proposeWithCoupon(t)

	got, _ := r.svc.Approve(context.Background(), e.ID, "123456")

	if !strings.Contains(got.Detail, "MARIA10") || !strings.Contains(got.Detail, "borralo a mano") {
		t.Fatalf("detalle = %q", got.Detail)
	}
}

func TestApprove_RejectedMailDeletesTheCoupon(t *testing.T) {
	r := bigCartRig(t)
	r.mailer.err = recovery.ErrMailRejected
	e := r.proposeWithCoupon(t)

	got, _ := r.svc.Approve(context.Background(), e.ID, "123456")

	if got.Status != recovery.StatusFailed || len(r.coupons.deleted) != 1 {
		t.Fatalf("mail = %+v, borrados = %v", got, r.coupons.deleted)
	}
}

func TestApprove_UncertainMailKeepsTheCoupon(t *testing.T) {
	r := bigCartRig(t)
	r.mailer.err = errors.New("se cortó la conexión")
	e := r.proposeWithCoupon(t)

	got, _ := r.svc.Approve(context.Background(), e.ID, "123456")

	if got.Status != recovery.StatusUncertain || len(r.coupons.deleted) != 0 || got.CouponCode != "MARIA10" {
		t.Fatalf("mail = %+v, borrados = %v", got, r.coupons.deleted)
	}
}

func TestApprove_SkippedCartCreatesNoCoupon(t *testing.T) {
	r := bigCartRig(t)
	e := r.proposeWithCoupon(t)
	r.store.unsub["ana@example.com"] = true

	got, _ := r.svc.Approve(context.Background(), e.ID, "123456")

	if got.Status != recovery.StatusSkipped || len(r.coupons.created) != 0 {
		t.Fatalf("mail = %+v, creados = %v", got, r.coupons.created)
	}
}

func TestRender_PreviewShowsTheCodeToTry(t *testing.T) {
	r := newRig(t)
	e := designedEmail()
	e.CheckoutID, e.CouponPercent = 9124821, 10

	m, err := r.svc.Render(e)

	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ANA10", "10 %", "aplicado en tu carrito", "22/12"} {
		if !strings.Contains(m.HTML, want) || !strings.Contains(m.Text, want) {
			t.Errorf("falta %q", want)
		}
	}
}

func TestApprove_CartShrankBelowTheLimitSendsNothing(t *testing.T) {
	r := bigCartRig(t)
	e := r.proposeWithCoupon(t)
	c := r.carts.carts[7]
	c.Total = domain.Money{Cents: 50_000 * 100}
	r.carts.carts[7] = c

	got, err := r.svc.Approve(context.Background(), e.ID, "123456")

	if err != nil || got.Status != recovery.StatusFailed || !strings.Contains(got.Detail, "100.000 pesos") ||
		len(r.coupons.created) != 0 || len(r.mailer.sent) != 0 {
		t.Fatalf("mail = %+v, err = %v", got, err)
	}
}

func TestApprove_CouponIsSavedBeforeTheMailGoesOut(t *testing.T) {
	r := bigCartRig(t)
	e := r.proposeWithCoupon(t)
	var atSend recovery.Email
	r.mailer.before = func() { atSend = r.store.emails[e.ID] }

	if _, err := r.svc.Approve(context.Background(), e.ID, "123456"); err != nil {
		t.Fatal(err)
	}
	if atSend.Status != recovery.StatusSending || atSend.CouponID != 901 || atSend.CouponCode != "MARIA10" {
		t.Fatalf("guardado al mandar = %+v", atSend)
	}
}

func TestApprove_OtherInvalidInputDoesNotTryMoreCodes(t *testing.T) {
	r := bigCartRig(t)
	r.coupons.createErr = domain.NewError(domain.KindInvalidInput, "fake", errors.New("Tiendanube respondió 422: value: invalid"))
	e := r.proposeWithCoupon(t)

	got, _ := r.svc.Approve(context.Background(), e.ID, "123456")

	if got.Status != recovery.StatusFailed || r.coupons.attempts != 1 || !strings.Contains(got.Detail, "value: invalid") {
		t.Fatalf("mail = %+v, intentos = %d", got, r.coupons.attempts)
	}
}

func TestApprove_UncertainCreateAsksToCheckTiendanube(t *testing.T) {
	r := bigCartRig(t)
	r.coupons.createErr = domain.NewError(domain.KindUpstream, "fake", errors.New("Tiendanube no respondió"))
	e := r.proposeWithCoupon(t)

	got, _ := r.svc.Approve(context.Background(), e.ID, "123456")

	if got.Status != recovery.StatusFailed || !strings.Contains(got.Detail, "Fijate en Tiendanube si quedó el cupón MARIA10") {
		t.Fatalf("detalle = %q", got.Detail)
	}
}

func TestApprove_CouponAlreadyGoneCountsAsDeleted(t *testing.T) {
	r := bigCartRig(t)
	r.carts.couponErr = errors.New("se cortó")
	r.coupons.deleteErr = domain.NewError(domain.KindNotFound, "fake", errors.New("no existe"))
	e := r.proposeWithCoupon(t)

	got, _ := r.svc.Approve(context.Background(), e.ID, "123456")

	if strings.Contains(got.Detail, "borralo a mano") {
		t.Fatalf("detalle = %q", got.Detail)
	}
}
