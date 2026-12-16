package approvalweb

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/app/creativeapp"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

type fakeUploads struct {
	got  []creativeapp.UploadRequest
	body []byte
	err  error
}

func (f *fakeUploads) Upload(_ context.Context, r creativeapp.UploadRequest) (creative.Object, error) {
	f.got = append(f.got, r)
	if r.Proof != goodCode {
		return creative.Object{}, fmt.Errorf("%w: código incorrecto o vencido", registryapp.ErrApprovalUnverified)
	}
	if f.err != nil {
		return creative.Object{}, f.err
	}
	b, _ := io.ReadAll(r.Body)
	f.body = b
	return creative.Object{Key: "uploads/20261212-190000-" + r.Filename, Size: int64(len(b))}, nil
}

func newUploadHandler(t *testing.T, fu *fakeUploads) (http.Handler, string) {
	t.Helper()
	signer := newTestSigner(t, testNow)
	h := NewHandler(signer, &fakeRegistry{}, "https://mcp.example", slog.New(slog.NewTextHandler(io.Discard, nil)), WithUploads(fu))
	link, _ := NewLinks("https://mcp.example", signer).Upload()
	return h, link
}

type part struct{ name, filename, value string }

func postMultipart(h http.Handler, token string, parts []part, origin string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, p := range parts {
		if p.filename != "" {
			fw, _ := mw.CreateFormFile(p.name, p.filename)
			_, _ = fw.Write([]byte(p.value))
			continue
		}
		_ = mw.WriteField(p.name, p.value)
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "https://mcp.example"+PathUpload+"?t="+url.QueryEscape(token), &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", origin)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func uploadParts(code string) []part {
	return []part{{"code", "", code}, {"folder", "", "ads"}, {"file", "gorra.jpg", "JPEGDATA"}}
}

func TestUploadPage_ShowsTheFormWithCodeBeforeTheFile(t *testing.T) {
	h, link := newUploadHandler(t, &fakeUploads{})

	rr := get(h, strings.TrimPrefix(link, "https://mcp.example"))

	body := rr.Body.String()
	if rr.Code != http.StatusOK || !strings.Contains(body, `enctype="multipart/form-data"`) {
		t.Fatalf("status %d, cuerpo %s", rr.Code, body)
	}
	if !strings.Contains(body, `action="`+PathUpload+`?t=`) {
		t.Error("el link tiene que ir en la URL del formulario: se verifica antes de leer el cuerpo")
	}
	if strings.Index(body, `name="code"`) > strings.Index(body, `name="file"`) {
		t.Error("el código tiene que ir antes del archivo: se verifica antes de leerlo")
	}
	for _, want := range []string{`value="ads"`, `value="music"`, "200,0 MB"} {
		if !strings.Contains(body, want) {
			t.Errorf("falta %q en la página", want)
		}
	}
}

func TestUploadPage_GoodCodeStoresTheFile(t *testing.T) {
	fu := &fakeUploads{}
	h, link := newUploadHandler(t, fu)

	rr := postMultipart(h, tokenOf(t, link), uploadParts(goodCode), "https://mcp.example")

	if rr.Code != http.StatusOK || string(fu.body) != "JPEGDATA" {
		t.Fatalf("status %d, cuerpo %q, guardado %q", rr.Code, rr.Body.String(), fu.body)
	}
	if r := fu.got[0]; r.Folder != "ads" || r.Filename != "gorra.jpg" {
		t.Errorf("pedido = %+v", r)
	}
	if !strings.Contains(rr.Body.String(), "uploads/20261212-190000-gorra.jpg") || !strings.Contains(rr.Body.String(), PathUpload+"?t=") {
		t.Error("la respuesta no muestra la clave o el link para subir otro")
	}
}

func TestUploadPage_WrongCodeShowsTheError(t *testing.T) {
	fu := &fakeUploads{}
	h, link := newUploadHandler(t, fu)

	rr := postMultipart(h, tokenOf(t, link), uploadParts("000000"), "https://mcp.example")

	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "código incorrecto") {
		t.Fatalf("status %d, cuerpo %s", rr.Code, rr.Body.String())
	}
	if fu.body != nil {
		t.Error("se leyó el archivo con un código malo")
	}
}

func TestUploadPage_FileBeforeTheCodeIsRejected(t *testing.T) {
	fu := &fakeUploads{}
	h, link := newUploadHandler(t, fu)
	parts := []part{{"file", "gorra.jpg", "JPEGDATA"}, {"code", "", goodCode}, {"folder", "", "ads"}}

	rr := postMultipart(h, tokenOf(t, link), parts, "https://mcp.example")

	if rr.Code != http.StatusBadRequest || len(fu.got) != 0 {
		t.Fatalf("status %d, llamadas %d", rr.Code, len(fu.got))
	}
}

func TestUploadPage_RejectsOtherSitesAndOtherLinks(t *testing.T) {
	fu := &fakeUploads{}
	h, link := newUploadHandler(t, fu)
	if rr := postMultipart(h, tokenOf(t, link), uploadParts(goodCode), "https://evil.example"); rr.Code != http.StatusForbidden {
		t.Errorf("otro sitio: status %d", rr.Code)
	}
	signer := newTestSigner(t, testNow)
	capToken, _ := signer.Sign(SubjectDailyCap, 0)
	if rr := postMultipart(h, capToken, uploadParts(goodCode), "https://mcp.example"); rr.Code != http.StatusNotFound {
		t.Errorf("link del tope: status %d", rr.Code)
	}
	if rr := get(h, PathUpload+"?t="+url.QueryEscape(capToken)); rr.Code != http.StatusNotFound {
		t.Errorf("GET con link del tope: status %d", rr.Code)
	}
	if len(fu.got) != 0 {
		t.Error("se llamó al servicio con un pedido rechazado")
	}
}

func TestUploadPage_InvalidFileShowsTheReason(t *testing.T) {
	fu := &fakeUploads{err: domain.NewError(domain.KindInvalidInput, "fake", fmt.Errorf("%w: el contenido no es un .jpg de verdad", creative.ErrInvalidUpload))}
	h, link := newUploadHandler(t, fu)

	rr := postMultipart(h, tokenOf(t, link), uploadParts(goodCode), "https://mcp.example")

	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "no es un .jpg de verdad") {
		t.Fatalf("status %d, cuerpo %s", rr.Code, rr.Body.String())
	}
}

func TestUploadPage_BadLinkIsRejectedBeforeReadingTheBody(t *testing.T) {
	fu := &fakeUploads{}
	h, _ := newUploadHandler(t, fu)
	body := &countingBody{}
	req := httptest.NewRequest(http.MethodPost, "https://mcp.example"+PathUpload+"?t=basura", body)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	req.Header.Set("Origin", "https://mcp.example")
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound || body.read != 0 || len(fu.got) != 0 {
		t.Fatalf("status %d, bytes leídos %d", rr.Code, body.read)
	}
}

func TestPaths_IncludeTheNewPages(t *testing.T) {
	paths := strings.Join(Paths(), " ")
	for _, p := range []string{PathUpload, PathRecoveryBatch, PathApprove, PathCreativeDeletion} {
		if !strings.Contains(paths, p) {
			t.Errorf("falta %s en Paths(): el servidor no la montaría", p)
		}
	}
}

type countingBody struct{ read int }

func (c *countingBody) Read(p []byte) (int, error) {
	c.read += len(p)
	return 0, io.EOF
}
