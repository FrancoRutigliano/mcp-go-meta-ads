package ports

import (
	"context"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/mailevent"
)

// MailEventStore guarda los avisos de Resend (DECISIONES.md #58).
type MailEventStore interface {
	// SaveMailEvent guarda el aviso. false si ya estaba: Resend reintenta
	// con el mismo id.
	SaveMailEvent(ctx context.Context, e mailevent.Event) (bool, error)
	// RecipientOf es la dirección a la que mandamos el mail con ese id de
	// Resend. false si no es un mail nuestro.
	RecipientOf(ctx context.Context, emailID string) (string, bool, error)
	// MailResults son los mails (de carrito, post compra y de campaña, o sólo
	// los de kind) que salieron desde since, del más nuevo al más viejo, como
	// mucho limit, con lo que avisó Resend.
	MailResults(ctx context.Context, since time.Time, kind mailevent.MailKind, limit int) ([]mailevent.Result, error)
}
