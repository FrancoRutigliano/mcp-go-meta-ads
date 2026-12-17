// Package mailresults guarda lo que avisa Resend de cada mail y lo devuelve
// para medir (DECISIONES.md #58).
package mailresults

import (
	"context"
	"fmt"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailevent"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

const (
	// DefaultDays es la ventana por defecto de los resultados.
	DefaultDays = 30
	// MaxDays es la ventana más larga.
	MaxDays = 180
	// MaxResults es cuántos mails se devuelven como mucho.
	MaxResults = 200
)

// Unsubscriber da de baja una dirección.
type Unsubscriber interface {
	Unsubscribe(ctx context.Context, address string, at time.Time) error
}

// Service guarda y lee los resultados.
type Service struct {
	store ports.MailEventStore
	unsub Unsubscriber
	now   func() time.Time
}

// New arma el servicio.
func New(store ports.MailEventStore, unsub Unsubscriber, now func() time.Time) *Service {
	return &Service{store: store, unsub: unsub, now: now}
}

// Record guarda un aviso ya verificado. Si la persona se quejó de spam o la
// dirección no existe, la da de baja: no se le escribe más. La dirección sale
// de nuestra base, no del aviso. La baja se repite en cada reintento de Resend
// (no cambia nada si ya estaba), así un error a mitad de camino no la pierde.
func (s *Service) Record(ctx context.Context, e mailevent.Event) error {
	const op = "mailresults.Record"
	if err := e.Validate(); err != nil {
		return domain.NewError(domain.KindInvalidInput, op, err)
	}
	if _, err := s.store.SaveMailEvent(ctx, e); err != nil {
		return err
	}
	if !e.StopsMailing() {
		return nil
	}
	to, ours, err := s.store.RecipientOf(ctx, e.EmailID)
	if err != nil {
		return err
	}
	address := recovery.NormalizeAddress(to)
	if !ours || address == "" {
		return nil
	}
	if err := s.unsub.Unsubscribe(ctx, address, e.At); err != nil {
		return fmt.Errorf("%s: dar de baja: %w", op, err)
	}
	return nil
}

// Results son los mails que salieron en los últimos days días (0 =
// DefaultDays), de un tipo o de todos (kind vacío), con lo que avisó Resend.
func (s *Service) Results(ctx context.Context, days int, kind string) ([]mailevent.Result, error) {
	const op = "mailresults.Results"
	if days == 0 {
		days = DefaultDays
	}
	if days < 1 || days > MaxDays {
		return nil, domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("days va de 1 a %d", MaxDays))
	}
	k, err := mailevent.ParseMailKind(kind)
	if err != nil {
		return nil, domain.NewError(domain.KindInvalidInput, op, err)
	}
	return s.store.MailResults(ctx, s.now().AddDate(0, 0, -days), k, MaxResults)
}
