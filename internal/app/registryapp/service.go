// Package registryapp contiene los casos de uso del registro compartido
// (docs/ORQUESTACION.md, sección 5.5): recomendaciones, mediciones, lecciones,
// estados de anuncios y tope de gasto.
package registryapp

import (
	"context"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// AdReader lee un anuncio de Meta. Lo implementa el cliente de Meta.
type AdReader interface {
	GetAd(ctx context.Context, id string) (domain.Ad, error)
}

// Service agrupa los casos de uso del registro.
type Service struct {
	store    ports.RegistryStore
	verifier ApprovalVerifier
	loc      *time.Location
	now      func() time.Time
	// ads verifica en Meta que un anuncio esté pausado antes de registrarlo
	// como pausado. nil = no se verifica (tests y arranque sin Meta).
	ads AdReader
}

// New construye el servicio. loc es la zona horaria de la cuenta (define el
// "día" del tope de gasto) y verifier decide si una aprobación es de Franco.
func New(store ports.RegistryStore, verifier ApprovalVerifier, loc *time.Location, now func() time.Time) *Service {
	return &Service{store: store, verifier: verifier, loc: loc, now: now}
}

// WithAdReader devuelve una copia del servicio que verifica en Meta las pausas
// que se registran con set_ad_state.
func (s *Service) WithAdReader(ads AdReader) *Service {
	out := *s
	out.ads = ads
	return &out
}

func (s *Service) withClock(now func() time.Time) *Service {
	out := *s
	out.now = now
	return &out
}

func (s *Service) today() string {
	return s.now().In(s.loc).Format(time.DateOnly)
}

// Today devuelve la fecha de hoy (AAAA-MM-DD) en la zona horaria de la cuenta.
func (s *Service) Today() string { return s.today() }
