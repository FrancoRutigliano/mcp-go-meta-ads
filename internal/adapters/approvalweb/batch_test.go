package approvalweb

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/recoveryapp"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

type fakeBatches struct {
	pending []recovery.Email
	cutoffs []time.Time
	ids     []int64
	err     error
}

func (f *fakeBatches) PendingBatch(_ context.Context, cutoff time.Time) ([]recovery.Email, error) {
	f.cutoffs = append(f.cutoffs, cutoff)
	return f.pending, nil
}

func (f *fakeBatches) ApproveBatch(_ context.Context, cutoff time.Time, ids []int64, proof string) ([]recoveryapp.BatchItem, error) {
	f.cutoffs = append(f.cutoffs, cutoff)
	if proof != goodCode {
		return nil, fmt.Errorf("%w: código incorrecto o vencido", registryapp.ErrApprovalUnverified)
	}
	if f.err != nil {
		return nil, f.err
	}
	f.ids = ids
	out := make([]recoveryapp.BatchItem, 0, len(ids))
	for _, id := range ids {
		e := sampleEmail()
		e.ID = id
		status := recovery.StatusSent
		if id == 12 {
			status = recovery.StatusSkipped
		}
		out = append(out, recoveryapp.BatchItem{Email: e.WithStatus(status, "el carrito ya se convirtió en compra")})
	}
	return out, nil
}

func twoPending() []recovery.Email {
	a, b := sampleEmail(), sampleEmail()
	a.ID, b.ID = 11, 12
	b.To, b.ContactName = "beto@example.com", "Beto"
	return []recovery.Email{a, b}
}

func newBatchHandler(t *testing.T, fb *fakeBatches) (http.Handler, string) {
	t.Helper()
	signer := newTestSigner(t, testNow)
	h := NewHandler(signer, &fakeRegistry{}, "https://mcp.example", slog.New(slog.NewTextHandler(io.Discard, nil)), WithRecoveryBatches(fb))
	link, _ := NewLinks("https://mcp.example", signer).RecoveryBatch(testNow)
	return h, link
}

func TestBatchPage_ListsEveryPendingEmailWithItsOwnPreviewLink(t *testing.T) {
	fb := &fakeBatches{pending: twoPending()}
	h, link := newBatchHandler(t, fb)

	rr := get(h, strings.TrimPrefix(link, "https://mcp.example"))

	body := rr.Body.String()
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rr.Code, body)
	}
	for _, want := range []string{`name="id" value="11" checked`, `name="id" value="12" checked`, "beto@example.com",
		PathRecoveryEmail + "?t=", "2 mails", "Ana &lt;b&gt;"} {
		if !strings.Contains(body, want) {
			t.Errorf("falta %q", want)
		}
	}
	if !fb.cutoffs[0].Equal(testNow) {
		t.Errorf("corte = %v, quiero el del link", fb.cutoffs[0])
	}
}

func TestBatchPage_EmptyBatchSaysSo(t *testing.T) {
	h, link := newBatchHandler(t, &fakeBatches{})

	rr := get(h, strings.TrimPrefix(link, "https://mcp.example"))

	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "No hay mails esperando") || strings.Contains(rr.Body.String(), "<form") {
		t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
	}
}

func TestBatchPage_OneCodeApprovesTheTickedEmails(t *testing.T) {
	fb := &fakeBatches{pending: twoPending()}
	h, link := newBatchHandler(t, fb)
	form := url.Values{"t": {tokenOf(t, link)}, "code": {goodCode}, "id": {"11", "12"}}

	rr := post(h, PathRecoveryBatch, form, nil)

	body := rr.Body.String()
	if rr.Code != http.StatusOK || len(fb.ids) != 2 || fb.ids[0] != 11 || fb.ids[1] != 12 {
		t.Fatalf("status %d, ids %v: %s", rr.Code, fb.ids, body)
	}
	for _, want := range []string{"1 enviado", "1 sin mandar", "ya se mandó", "no se mandó", "el carrito ya se convirtió en compra"} {
		if !strings.Contains(body, want) {
			t.Errorf("falta %q en el resultado", want)
		}
	}
}

func TestBatchPage_WrongCodeOrCapShowsTheErrorAndKeepsTheList(t *testing.T) {
	fb := &fakeBatches{pending: twoPending()}
	h, link := newBatchHandler(t, fb)
	form := url.Values{"t": {tokenOf(t, link)}, "code": {"000000"}, "id": {"11"}}
	rr := post(h, PathRecoveryBatch, form, nil)
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "código incorrecto") ||
		!strings.Contains(rr.Body.String(), `value="12"`) {
		t.Fatalf("código malo: status %d: %s", rr.Code, rr.Body.String())
	}

	fb.err = domain.NewError(domain.KindInvalidInput, "fake", fmt.Errorf("%w: hoy quedan 1", recovery.ErrDailyCapReached))
	form.Set("code", goodCode)
	rr = post(h, PathRecoveryBatch, form, nil)
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "hoy quedan 1") {
		t.Fatalf("tope: status %d: %s", rr.Code, rr.Body.String())
	}
}

func TestBatchPage_RejectsBadIDsAndOtherLinks(t *testing.T) {
	fb := &fakeBatches{pending: twoPending()}
	h, link := newBatchHandler(t, fb)
	rr := post(h, PathRecoveryBatch, url.Values{"t": {tokenOf(t, link)}, "code": {goodCode}, "id": {"11", "x"}}, nil)
	if rr.Code != http.StatusUnprocessableEntity || fb.ids != nil {
		t.Errorf("id inválido: status %d", rr.Code)
	}
	capToken, _ := newTestSigner(t, testNow).Sign(SubjectDailyCap, 0)
	if rr := get(h, PathRecoveryBatch+"?t="+url.QueryEscape(capToken)); rr.Code != http.StatusNotFound {
		t.Errorf("link del tope: status %d", rr.Code)
	}
}
