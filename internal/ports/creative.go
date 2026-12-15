package ports

import (
	"context"
	"io"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

// ObjectStore es el bucket privado de los creativos. Los errores de un archivo
// que no existe envuelven creative.ErrNotFound.
type ObjectStore interface {
	Put(ctx context.Context, key string, body io.Reader, size int64, contentType string) error
	Get(ctx context.Context, key string) (io.ReadCloser, creative.Object, error)
	Stat(ctx context.Context, key string) (creative.Object, error)
	Delete(ctx context.Context, key string) error
	// List devuelve los archivos que empiezan con prefix ("" = todos).
	List(ctx context.Context, prefix string) ([]creative.Object, error)
	// PresignGet es una URL de lectura que vence en ttl.
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
}

// CreativeStore guarda qué anuncio usa cada archivo y los pedidos de borrado.
type CreativeStore interface {
	// CreativeAds devuelve, por clave, los anuncios que usan cada archivo.
	CreativeAds(ctx context.Context) (map[string][]string, error)
	// CreateCreativeDeletion guarda el pedido pendiente;
	// creative.ErrAlreadyProposed si el archivo ya tiene uno.
	CreateCreativeDeletion(ctx context.Context, d creative.Deletion) (creative.Deletion, error)
	GetCreativeDeletion(ctx context.Context, id int64) (creative.Deletion, error)
	// PendingCreativeDeletion es el pedido pendiente del archivo, si hay.
	PendingCreativeDeletion(ctx context.Context, key string) (creative.Deletion, bool, error)
	// UpdateCreativeDeletion guarda d sólo si sigue en from;
	// registry.ErrConflict si cambió.
	UpdateCreativeDeletion(ctx context.Context, d creative.Deletion, from creative.Status) error
}
