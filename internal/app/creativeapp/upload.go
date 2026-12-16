package creativeapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

// ActionUploadCreative es la acción que verifica el código al subir un archivo.
const ActionUploadCreative = "upload_creative"

// sniffBytes es lo que mira http.DetectContentType.
const sniffBytes = 512

var (
	// ErrEmptyUpload: no llegó ningún byte.
	ErrEmptyUpload = errors.New("el archivo está vacío")
	// ErrUploadTooLarge: se pasa del tope de su tipo.
	ErrUploadTooLarge = errors.New("el archivo es demasiado grande")
	// ErrUploadExists: ya hay un archivo con esa clave; no se pisa.
	ErrUploadExists = errors.New("ya hay un archivo con ese nombre: esperá un segundo y subilo de nuevo")
)

// UploadRequest es un archivo que Franco sube desde la página /subir.
type UploadRequest struct {
	Folder   string // ads o music
	Filename string
	Proof    string // código de 6 dígitos
	// DeclaredSize es el largo del envío que anunció el navegador (0 = no se
	// sabe). Si ya no entra, se rechaza antes de gastar el código.
	DeclaredSize int64
	// Body se lee recién después de verificar el código.
	Body io.Reader
}

// Upload guarda un archivo de Franco en el bucket (DECISIONES.md #53). El
// nombre se valida antes de gastar el código y el archivo se lee recién
// después: sin código válido no se guarda ni un byte, ni en disco.
func (s *Service) Upload(ctx context.Context, r UploadRequest) (creative.Object, error) {
	const op = "creativeapp.Upload"
	folder, err := creative.ParseUploadFolder(r.Folder)
	if err != nil {
		return creative.Object{}, invalid(op, err)
	}
	key, err := creative.UploadKey(folder, r.Filename, s.now())
	if err != nil {
		return creative.Object{}, invalid(op, err)
	}
	if creative.TooLargeForUpload(key, r.DeclaredSize) {
		return creative.Object{}, invalid(op, fmt.Errorf("%w: el tope es %s", ErrUploadTooLarge, creative.SizeText(creative.MaxUploadBytes(key))))
	}
	if err := s.verifyUpload(ctx, r.Proof); err != nil {
		return creative.Object{}, err
	}
	if err := s.ensureFree(ctx, op, key); err != nil {
		return creative.Object{}, err
	}
	// Con el código gastado, la subida sigue aunque se corte la conexión
	// después de leer el archivo.
	return s.save(ctx, op, key, r.Body)
}

func (s *Service) verifyUpload(ctx context.Context, proof string) error {
	identity, err := s.verifier.Verify(ctx, registryapp.ApprovalRequest{
		Action: ActionUploadCreative, ApprovedBy: "página de subida", Proof: proof})
	if err != nil {
		return err
	}
	if identity == "" {
		return registryapp.ErrApprovalUnverified
	}
	return nil
}

func (s *Service) ensureFree(ctx context.Context, op, key string) error {
	_, err := s.objects.Stat(ctx, key)
	switch {
	case err == nil:
		return invalid(op, ErrUploadExists)
	case errors.Is(err, creative.ErrNotFound):
		return nil
	default:
		return err
	}
}

// save pasa el archivo por un temporal (el bucket necesita el tamaño), mira
// los primeros bytes y lo sube.
func (s *Service) save(ctx context.Context, op, key string, body io.Reader) (creative.Object, error) {
	tmp, err := os.CreateTemp(s.tempDir, "upload-*")
	if err != nil {
		return creative.Object{}, fmt.Errorf("%s: temporal: %w", op, err)
	}
	defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }()

	limit := s.maxBytes(key)
	n, err := io.Copy(tmp, io.LimitReader(body, limit+1))
	switch {
	case err != nil:
		return creative.Object{}, invalid(op, fmt.Errorf("no se pudo leer el archivo: %w", err))
	case n == 0:
		return creative.Object{}, invalid(op, ErrEmptyUpload)
	case n > limit:
		return creative.Object{}, invalid(op, fmt.Errorf("%w: el tope es %s", ErrUploadTooLarge, creative.SizeText(limit)))
	}
	contentType, err := sniff(tmp, key)
	if err != nil {
		return creative.Object{}, invalid(op, err)
	}
	if err := s.objects.Put(context.WithoutCancel(ctx), key, tmp, n, contentType); err != nil {
		return creative.Object{}, err
	}
	return creative.Object{Key: key, Size: n, LastModified: s.now(), ContentType: contentType}, nil
}

// sniff lee el principio del temporal y lo deja listo para subir desde el 0.
func sniff(f *os.File, key string) (string, error) {
	head := make([]byte, sniffBytes)
	n, err := f.ReadAt(head, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("no se pudo leer el archivo: %w", err)
	}
	contentType, err := creative.CheckUploadContent(key, http.DetectContentType(head[:n]), head[:n])
	if err != nil {
		return "", err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("no se pudo releer el archivo: %w", err)
	}
	return contentType, nil
}
