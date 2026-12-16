package creativeapp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

var jpegBytes = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{1}, 600)...)

func newUploadFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture()
	f.verifier.action = ActionUploadCreative
	f.svc.tempDir = t.TempDir()
	return f
}

func upload(f *fixture, folder, name, code string, body io.Reader) (creative.Object, error) {
	return f.svc.Upload(context.Background(), UploadRequest{Folder: folder, Filename: name, Proof: code, Body: body})
}

func TestUpload_StoresTheFileUnderUploadsWithItsRealType(t *testing.T) {
	f := newUploadFixture(t)

	got, err := upload(f, "ads", "Gorra Roja.JPG", "123456", bytes.NewReader(jpegBytes))

	if err != nil {
		t.Fatal(err)
	}
	if got.Key != "uploads/20261215-090000-gorra-roja.jpg" || got.Size != int64(len(jpegBytes)) || got.ContentType != "image/jpeg" {
		t.Errorf("subido = %+v", got)
	}
	if !bytes.Equal(f.objects.put[got.Key], jpegBytes) {
		t.Error("el bucket no recibió el archivo entero")
	}
	if left, _ := filepath.Glob(filepath.Join(f.svc.tempDir, "upload-*")); len(left) != 0 {
		t.Errorf("quedaron temporales: %v", left)
	}
}

func TestUpload_WrongCodeDoesNotReadTheFile(t *testing.T) {
	f := newUploadFixture(t)
	body := &countingReader{r: bytes.NewReader(jpegBytes)}

	_, err := upload(f, "ads", "gorra.jpg", "000000", body)

	if !errors.Is(err, registryapp.ErrApprovalUnverified) {
		t.Fatalf("err = %v, quiero ErrApprovalUnverified", err)
	}
	if body.n != 0 || len(f.objects.put) != 0 {
		t.Errorf("se leyeron %d bytes o se subió algo sin código válido", body.n)
	}
}

func TestUpload_BadNameFailsBeforeSpendingTheCode(t *testing.T) {
	f := newUploadFixture(t)

	_, err := upload(f, "ads", "cancion.mp3", "123456", bytes.NewReader(jpegBytes))

	if !errors.Is(err, creative.ErrInvalidUpload) || domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("err = %v, quiero ErrInvalidUpload de entrada inválida", err)
	}
	if f.verifier.calls != 0 {
		t.Error("gastó el código con un archivo que no iba a aceptar")
	}
}

func TestUpload_RejectsContentThatDoesNotMatchTheExtension(t *testing.T) {
	f := newUploadFixture(t)

	_, err := upload(f, "ads", "foto.jpg", "123456", strings.NewReader("<html><script>alert(1)</script></html>"))

	if !errors.Is(err, creative.ErrInvalidUpload) || len(f.objects.put) != 0 {
		t.Fatalf("err = %v, subidos = %d", err, len(f.objects.put))
	}
}

func TestUpload_RejectsEmptyAndOversizedFiles(t *testing.T) {
	f := newUploadFixture(t)
	if _, err := upload(f, "ads", "vacia.jpg", "123456", strings.NewReader("")); !errors.Is(err, ErrEmptyUpload) {
		t.Errorf("vacío: %v", err)
	}
	f.svc.maxBytes = func(string) int64 { return 100 }
	if _, err := upload(f, "ads", "grande.jpg", "123456", bytes.NewReader(jpegBytes)); !errors.Is(err, ErrUploadTooLarge) {
		t.Errorf("grande: %v", err)
	}
	if len(f.objects.put) != 0 {
		t.Error("subió un archivo rechazado")
	}
}

func TestUpload_DeclaredOversizeFailsBeforeSpendingTheCode(t *testing.T) {
	f := newUploadFixture(t)

	_, err := f.svc.Upload(context.Background(), UploadRequest{Folder: "ads", Filename: "foto.jpg", Proof: "123456",
		DeclaredSize: 300 << 20, Body: bytes.NewReader(jpegBytes)})

	if !errors.Is(err, ErrUploadTooLarge) || f.verifier.calls != 0 {
		t.Fatalf("err = %v, verificaciones = %d", err, f.verifier.calls)
	}
}

func TestUpload_DoesNotOverwriteAnExistingFile(t *testing.T) {
	f := newUploadFixture(t)
	f.objects.objects["uploads/20261215-090000-gorra.jpg"] = creative.Object{Key: "uploads/20261215-090000-gorra.jpg"}

	_, err := upload(f, "ads", "gorra.jpg", "123456", bytes.NewReader(jpegBytes))

	if !errors.Is(err, ErrUploadExists) {
		t.Fatalf("err = %v, quiero ErrUploadExists", err)
	}
}

func TestUpload_BucketFailureIsReported(t *testing.T) {
	f := newUploadFixture(t)
	f.objects.failPut = domain.NewError(domain.KindUpstream, "fake", errors.New("bucket caído"))

	_, err := upload(f, "ads", "gorra.jpg", "123456", bytes.NewReader(jpegBytes))

	if domain.KindOf(err) != domain.KindUpstream {
		t.Fatalf("err = %v, quiero error del bucket", err)
	}
	if left, _ := os.ReadDir(f.svc.tempDir); len(left) != 0 {
		t.Error("quedó el temporal después del error")
	}
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}
