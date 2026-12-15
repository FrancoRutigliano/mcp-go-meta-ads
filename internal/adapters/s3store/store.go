// Package s3store es el bucket privado de Railway, que habla la API de S3
// (DECISIONES.md #48). Es la única pieza que conoce el SDK de AWS.
package s3store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

var _ ports.ObjectStore = (*Store)(nil)

const (
	// maxListed acota List: el bucket tiene pocos archivos.
	maxListed = 1000
	// maxPresignTTL es lo más que dura una URL firmada.
	maxPresignTTL = time.Hour
	// requestTimeout acota cada pedido que no sube ni baja un archivo.
	requestTimeout = 30 * time.Second
)

// Config es la conexión al bucket. Las claves nunca se loguean.
type Config struct {
	Endpoint  string
	Bucket    string
	Region    string
	AccessKey string
	SecretKey string
	// PathStyle arma las URL como endpoint/bucket/clave (para pruebas
	// locales); Railway usa bucket.endpoint/clave.
	PathStyle bool
}

// Store es el bucket.
type Store struct {
	client  *s3.Client
	presign *s3.PresignClient
	bucket  string
}

// New arma el cliente. No llama al bucket.
func New(cfg Config, httpClient *http.Client) *Store {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	client := s3.New(s3.Options{
		Region:       cfg.Region,
		BaseEndpoint: aws.String(cfg.Endpoint),
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		UsePathStyle: cfg.PathStyle,
		HTTPClient:   httpClient,
	})
	return &Store{client: client, presign: s3.NewPresignClient(client), bucket: cfg.Bucket}
}

// Put sube un archivo. Lo pisa si ya existía.
func (s *Store) Put(ctx context.Context, key string, body io.Reader, size int64, contentType string) error {
	const op = "s3store.Put"
	if err := creative.ValidateKey(key); err != nil {
		return domain.NewError(domain.KindInvalidInput, op, err)
	}
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &s.bucket, Key: &key, Body: body, ContentLength: aws.Int64(size), ContentType: aws.String(contentType),
	})
	return wrap(op, key, err)
}

// Get baja un archivo. Quien llama cierra el cuerpo.
func (s *Store) Get(ctx context.Context, key string) (io.ReadCloser, creative.Object, error) {
	const op = "s3store.Get"
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		return nil, creative.Object{}, wrap(op, key, err)
	}
	return out.Body, creative.Object{Key: key, Size: aws.ToInt64(out.ContentLength),
		LastModified: aws.ToTime(out.LastModified), ContentType: aws.ToString(out.ContentType)}, nil
}

// Stat lee tamaño, fecha y tipo sin bajar el archivo.
func (s *Store) Stat(ctx context.Context, key string) (creative.Object, error) {
	const op = "s3store.Stat"
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		return creative.Object{}, wrap(op, key, err)
	}
	return creative.Object{Key: key, Size: aws.ToInt64(out.ContentLength),
		LastModified: aws.ToTime(out.LastModified), ContentType: aws.ToString(out.ContentType)}, nil
}

// Delete borra un archivo. S3 no avisa si no existía.
func (s *Store) Delete(ctx context.Context, key string) error {
	const op = "s3store.Delete"
	if err := creative.ValidateKey(key); err != nil {
		return domain.NewError(domain.KindInvalidInput, op, err)
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.bucket, Key: &key})
	return wrap(op, key, err)
}

// List devuelve hasta maxListed archivos que empiezan con prefix.
func (s *Store) List(ctx context.Context, prefix string) ([]creative.Object, error) {
	const op = "s3store.List"
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	in := &s3.ListObjectsV2Input{Bucket: &s.bucket}
	if prefix != "" {
		in.Prefix = aws.String(prefix)
	}
	var out []creative.Object
	pages := s3.NewListObjectsV2Paginator(s.client, in)
	for pages.HasMorePages() && len(out) < maxListed {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, wrap(op, prefix, err)
		}
		for _, o := range page.Contents {
			out = append(out, creative.Object{Key: aws.ToString(o.Key), Size: aws.ToInt64(o.Size), LastModified: aws.ToTime(o.LastModified)})
		}
	}
	if len(out) > maxListed {
		out = out[:maxListed]
	}
	return out, nil
}

// PresignGet es una URL de lectura que vence en ttl (máximo una hora).
func (s *Store) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	const op = "s3store.PresignGet"
	if ttl <= 0 || ttl > maxPresignTTL {
		return "", domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("la URL firmada dura de 1 segundo a %s", maxPresignTTL))
	}
	req, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &key}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", wrap(op, key, err)
	}
	return req.URL, nil
}

// wrap traduce los errores del SDK: un archivo que no existe es
// creative.ErrNotFound; el resto, una falla del bucket con su código.
func wrap(op, key string, err error) error {
	if err == nil {
		return nil
	}
	var api smithy.APIError
	if errors.As(err, &api) {
		switch api.ErrorCode() {
		case "NotFound", "NoSuchKey":
			return domain.NewError(domain.KindNotFound, op, fmt.Errorf("%w: %s", creative.ErrNotFound, key))
		}
		return domain.NewError(domain.KindUpstream, op, fmt.Errorf("el bucket respondió %s con %s", api.ErrorCode(), key))
	}
	return domain.NewError(domain.KindUpstream, op, fmt.Errorf("no se pudo hablar con el bucket (%s): %w", key, err))
}
