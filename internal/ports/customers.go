package ports

import (
	"context"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/customer"
)

// CustomerSource son los clientes y sus compras pagadas en Tiendanube
// (DECISIONES.md #61).
type CustomerSource interface {
	ListCustomers(ctx context.Context) ([]customer.Customer, error)
	ListPurchases(ctx context.Context) ([]customer.Purchase, error)
}

// CustomerStore es la copia de los clientes en Postgres.
type CustomerStore interface {
	// CustomerCount es cuántos clientes tiene la copia.
	CustomerCount(ctx context.Context) (int, error)
	// RedactedCustomerIDs son los clientes que pidieron que se borren sus
	// datos: la copia no los vuelve a guardar.
	RedactedCustomerIDs(ctx context.Context) (map[int64]bool, error)
	// ReplaceCustomers cambia la copia entera por records, todo junto.
	// Saltea los clientes borrados aunque se hayan borrado durante la copia.
	ReplaceCustomers(ctx context.Context, records []customer.Record, at time.Time) error
	// RecordCustomerSync guarda cómo terminó una corrida.
	RecordCustomerSync(ctx context.Context, s customer.Sync) error
	// LastCustomerSync es la última corrida; ok la última que salió bien.
	LastCustomerSync(ctx context.Context) (last customer.Sync, found bool, err error)
	LastGoodCustomerSync(ctx context.Context) (ok customer.Sync, found bool, err error)
	// CustomerOverview y FindCustomers leen la copia a la hora now.
	CustomerOverview(ctx context.Context, now time.Time) (customer.Overview, error)
	FindCustomers(ctx context.Context, f customer.Filter, now time.Time) (customer.Segment, error)
	// RedactCustomer borra al cliente de la copia, lo anota para no volver a
	// guardarlo y borra su dirección y su nombre de los mails que le mandamos.
	RedactCustomer(ctx context.Context, r customer.Redaction, at time.Time) error
	// RedactStore borra la copia entera y las direcciones y nombres de todos
	// los mails (la tienda desinstaló la app).
	RedactStore(ctx context.Context) error
}
