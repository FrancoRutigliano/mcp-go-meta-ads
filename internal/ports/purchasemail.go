package ports

import (
	"context"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
)

// PaidOrderGateway son los pedidos pagados de Tiendanube, con lo que hace
// falta para el mail post compra (DECISIONES.md #60).
type PaidOrderGateway interface {
	ListPaidOrders(ctx context.Context, since time.Time) ([]purchasemail.Order, error)
}

// PurchaseMailStore guarda las plantillas y los mails post compra.
type PurchaseMailStore interface {
	CreatePurchaseTemplate(ctx context.Context, t purchasemail.Template) (purchasemail.Template, error)
	GetPurchaseTemplate(ctx context.Context, id int64) (purchasemail.Template, error)
	// ActivePurchaseTemplate es la plantilla que sale con cada compra.
	ActivePurchaseTemplate(ctx context.Context) (purchasemail.Template, bool, error)
	// ActivatePurchaseTemplate activa t (que tiene que seguir pendiente) y
	// pasa la activa anterior a reemplazada, todo junto. registry.ErrConflict
	// si t ya no estaba pendiente.
	ActivatePurchaseTemplate(ctx context.Context, t purchasemail.Template) error
	// StopPurchaseTemplate apaga t si sigue activa; registry.ErrConflict si no.
	StopPurchaseTemplate(ctx context.Context, t purchasemail.Template) error
	// ClaimPurchaseMail guarda el mail del pedido; false si el pedido ya
	// tenía uno (nunca se manda dos veces) o si la plantilla m.TemplateID ya
	// no está activa. Si m va a salir necesita lugar en el cupo (g):
	// mailquota.ErrNoRoom si no hay, y no se guarda nada.
	ClaimPurchaseMail(ctx context.Context, m purchasemail.Mail, g mailquota.Gate) (purchasemail.Mail, bool, error)
	// ReleasePurchaseMail borra el mail que sigue en "sending" cuando seguro
	// no salió (el proveedor pidió esperar), para reintentarlo después.
	ReleasePurchaseMail(ctx context.Context, id int64) error
	// UpdatePurchaseMail guarda m sólo si sigue en from; registry.ErrConflict si cambió.
	UpdatePurchaseMail(ctx context.Context, m purchasemail.Mail, from purchasemail.Status) error
	GetPurchaseMail(ctx context.Context, id int64) (purchasemail.Mail, error)
	// RecentPurchaseMails son los últimos limit mails, del más nuevo al más viejo.
	RecentPurchaseMails(ctx context.Context, limit int) ([]purchasemail.Mail, error)
}
