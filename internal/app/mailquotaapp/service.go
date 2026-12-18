// Package mailquotaapp son los casos de uso de los cupos de mails
// (DECISIONES.md #65): leer lo usado y libre, armar el pedido de lugar de
// cada envío y que Franco cambie la configuración con su código, sin redeploy.
package mailquotaapp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// ActionSetMailQuota es la acción que aprueba Franco al cambiar los cupos.
const ActionSetMailQuota = "set_mail_quota"

// errNoSettings: el servidor no armó la configuración al arrancar. Sin ella
// no sale ningún mail (falla cerrado).
var errNoSettings = errors.New("los cupos de mails no están configurados")

// Service son los cupos de mails.
type Service struct {
	store    ports.MailQuotaStore
	verifier registryapp.ApprovalVerifier
	loc      *time.Location
	now      func() time.Time
}

// New arma el servicio. loc es la zona de la cuenta: el día y el mes se
// cuentan en hora argentina.
func New(store ports.MailQuotaStore, verifier registryapp.ApprovalVerifier, loc *time.Location, now func() time.Time) *Service {
	return &Service{store: store, verifier: verifier, loc: loc, now: now}
}

// Status es la configuración que vale y lo usado y libre de hoy y del mes.
type Status struct {
	Settings mailquota.Settings
	Report   mailquota.Report
}

// Seed guarda initial si nunca hubo configuración y devuelve la que vale.
// La llama el servidor al arrancar; nunca pisa lo que cambió Franco.
func (s *Service) Seed(ctx context.Context, initial mailquota.Settings) (mailquota.Settings, error) {
	if err := initial.Validate(); err != nil {
		return mailquota.Settings{}, fmt.Errorf("la configuración inicial de los cupos: %w", err)
	}
	initial.SetAt = s.now()
	return s.store.SeedMailQuotaSettings(ctx, initial)
}

// Settings es la configuración que vale.
func (s *Service) Settings(ctx context.Context) (mailquota.Settings, error) {
	st, found, err := s.store.MailQuotaSettings(ctx)
	switch {
	case err != nil:
		return mailquota.Settings{}, err
	case !found:
		return mailquota.Settings{}, errNoSettings
	}
	return st, nil
}

// Status lee la configuración y lo usado.
func (s *Service) Status(ctx context.Context) (Status, error) {
	st, err := s.Settings(ctx)
	if err != nil {
		return Status{}, err
	}
	u, err := s.store.MailQuotaUsage(ctx, s.window())
	if err != nil {
		return Status{}, err
	}
	return Status{Settings: st, Report: st.Report(u)}, nil
}

// Kind es el cupo de k hoy: usado, reservado, tope y cuánto queda libre.
// Sirve para avisar antes (por ejemplo, antes de gastar un código); el que
// decide es el pedido de lugar al tomar el mail.
func (s *Service) Kind(ctx context.Context, k mailquota.Kind) (mailquota.KindReport, error) {
	st, err := s.Status(ctx)
	if err != nil {
		return mailquota.KindReport{}, err
	}
	for _, r := range st.Report.Kinds {
		if r.Kind == k {
			return r, nil
		}
	}
	return mailquota.KindReport{}, fmt.Errorf("el tipo de mail %q no tiene cupo", k)
}

// Gate es el pedido de lugar para mails mails de tipo k, contado desde hoy
// y desde el comienzo del mes.
func (s *Service) Gate(k mailquota.Kind, mails int) mailquota.Gate {
	return mailquota.Gate{Kind: k, Mails: mails, Window: s.window()}
}

// Update guarda la configuración nueva si es válida y el código de Franco
// es bueno. Se revisa antes de verificar, para no gastar un código en una
// configuración que no sirve. Vale desde el próximo mail, sin redeploy.
func (s *Service) Update(ctx context.Context, next mailquota.Settings, proof string) (mailquota.Settings, error) {
	const op = "mailquotaapp.Update"
	if err := next.Validate(); err != nil {
		return mailquota.Settings{}, domain.NewError(domain.KindInvalidInput, op, err)
	}
	identity, err := s.verifier.Verify(ctx, registryapp.ApprovalRequest{
		Action: ActionSetMailQuota, ApprovedBy: "página de cupos", Proof: proof})
	if err != nil {
		return mailquota.Settings{}, err
	}
	if identity == "" {
		return mailquota.Settings{}, registryapp.ErrApprovalUnverified
	}
	next.SetBy, next.SetAt = identity, s.now()
	return s.store.SaveMailQuotaSettings(ctx, next)
}

func (s *Service) window() mailquota.Window { return mailquota.WindowAt(s.now(), s.loc) }
