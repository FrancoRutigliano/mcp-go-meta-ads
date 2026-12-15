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

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

type fakeCreatives struct {
	d        creative.Deletion
	approved []int64
	err      error
}

func (f *fakeCreatives) Get(_ context.Context, id int64) (creative.Deletion, error) {
	if id != f.d.ID {
		return creative.Deletion{}, domain.NewError(domain.KindNotFound, "fake", fmt.Errorf("no existe %d", id))
	}
	return f.d, nil
}

func (f *fakeCreatives) Approve(_ context.Context, id int64, proof string) (creative.Deletion, error) {
	if f.err != nil {
		return f.d, f.err
	}
	if proof != goodCode {
		return f.d, fmt.Errorf("%w: código incorrecto o vencido", registryapp.ErrApprovalUnverified)
	}
	f.approved = append(f.approved, id)
	return f.d.WithStatus(creative.StatusDeleted, ""), nil
}

func (f *fakeCreatives) ViewURL(_ context.Context, key string) (string, error) {
	return "https://bucket.example/" + key + "?X-Amz-Signature=abc", nil
}

func newCreativesHandler(t *testing.T, fc *fakeCreatives) (http.Handler, string) {
	t.Helper()
	signer := newTestSigner(t, testNow)
	h := NewHandler(signer, &fakeRegistry{}, "https://mcp.example", slog.New(slog.NewTextHandler(io.Discard, nil)), WithCreatives(fc))
	link, _ := NewLinks("https://mcp.example", signer).CreativeDeletion(fc.d.ID)
	return h, link
}

func sampleDeletion() creative.Deletion {
	return creative.Deletion{ID: 4, Key: "final/13/final.mp4", Size: 3250585, Reason: "no vendió <nada>",
		Status: creative.StatusPending, ProposedAt: testNow}
}

func TestDeletionPage_ShowsFileSizeReasonAndViewLink(t *testing.T) {
	fc := &fakeCreatives{d: sampleDeletion()}
	h, link := newCreativesHandler(t, fc)

	rr := get(h, strings.TrimPrefix(link, "https://mcp.example"))
	body := rr.Body.String()
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d", rr.Code)
	}
	for _, want := range []string{"final/13/final.mp4", "3,1 MB", "no vendió &lt;nada&gt;", "Ver el archivo", "X-Amz-Signature=abc", "Aprobar y borrar"} {
		if !strings.Contains(body, want) {
			t.Errorf("falta %q en la página", want)
		}
	}
}

func TestDeletionPage_ApprovesWithTheCode(t *testing.T) {
	fc := &fakeCreatives{d: sampleDeletion()}
	h, link := newCreativesHandler(t, fc)

	bad := post(h, PathCreativeDeletion, url.Values{"t": {tokenOf(t, link)}, "code": {"000000"}}, nil)
	if bad.Code != http.StatusUnprocessableEntity || len(fc.approved) != 0 {
		t.Fatalf("código malo: status %d, aprobados %v", bad.Code, fc.approved)
	}
	ok := post(h, PathCreativeDeletion, url.Values{"t": {tokenOf(t, link)}, "code": {goodCode}}, nil)
	if ok.Code != http.StatusOK || !strings.Contains(ok.Body.String(), "Archivo borrado") || len(fc.approved) != 1 {
		t.Fatalf("código bueno: status %d, body %s", ok.Code, ok.Body.String())
	}
}

func TestDeletionPage_ShowsWhyItWasRefused(t *testing.T) {
	fc := &fakeCreatives{d: sampleDeletion(), err: domain.NewError(domain.KindInvalidInput, "fake", creative.ErrInUse)}
	h, link := newCreativesHandler(t, fc)
	rr := post(h, PathCreativeDeletion, url.Values{"t": {tokenOf(t, link)}, "code": {goodCode}}, nil)
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "anuncio activo") {
		t.Fatalf("status %d, body %s", rr.Code, rr.Body.String())
	}
}

func TestDeletionPage_ResolvedRequestHasNoFormAndShowsDetail(t *testing.T) {
	d := sampleDeletion().WithStatus(creative.StatusFailed, "el bucket no lo borró: 503")
	h, link := newCreativesHandler(t, &fakeCreatives{d: d})
	body := get(h, strings.TrimPrefix(link, "https://mcp.example")).Body.String()
	if strings.Contains(body, "<form") || !strings.Contains(body, "Motivo: el bucket no lo borró: 503") || !strings.Contains(body, "Estado: no se pudo borrar.") || strings.Contains(body, "Ver el archivo") {
		t.Fatalf("página = %s", body)
	}
}

func TestDeletionPage_RejectsALinkForAnotherSubject(t *testing.T) {
	fc := &fakeCreatives{d: sampleDeletion()}
	h, _ := newCreativesHandler(t, fc)
	signer := newTestSigner(t, testNow)
	mailLink, _ := NewLinks("https://mcp.example", signer).RecoveryEmail(4)
	rr := get(h, PathCreativeDeletion+"?t="+url.QueryEscape(tokenOf(t, mailLink)))
	if rr.Code != http.StatusNotFound {
		t.Fatalf("link de mail en la página de borrado: status %d", rr.Code)
	}
}
