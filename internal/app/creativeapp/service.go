// Package creativeapp maneja los archivos de los anuncios en el bucket
// privado: listarlos con el estado del anuncio que los usa y borrarlos sólo
// con el código de Franco (DECISIONES.md #48).
package creativeapp

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

const (
	// ActionApproveDeletion es la acción que verifica el código.
	ActionApproveDeletion = "approve_creative_deletion"
	// ViewURLTTL es lo que dura el link para ver un archivo.
	ViewURLTTL = 15 * time.Minute
)

// AdReader lee un anuncio de Meta (lo implementa el cliente de Meta).
type AdReader interface {
	GetAd(ctx context.Context, id string) (domain.Ad, error)
}

// Deps son las piezas del servicio.
type Deps struct {
	Objects  ports.ObjectStore
	Store    ports.CreativeStore
	Ads      AdReader
	Verifier registryapp.ApprovalVerifier
	// TempDir es donde pasan los archivos que sube Franco ("" = el del sistema).
	TempDir string
}

// Service son los creativos del bucket.
type Service struct {
	objects  ports.ObjectStore
	store    ports.CreativeStore
	ads      AdReader
	verifier registryapp.ApprovalVerifier
	tempDir  string
	maxBytes func(key string) int64
	now      func() time.Time
}

// New arma el servicio.
func New(d Deps, now func() time.Time) *Service {
	return &Service{objects: d.Objects, store: d.Store, ads: d.Ads, verifier: d.Verifier,
		tempDir: d.TempDir, maxBytes: creative.MaxUploadBytes, now: now}
}

// Listed es un archivo con los anuncios que lo usan y un link para verlo.
type Listed struct {
	creative.Object
	URL string // firmado, vence en ViewURLTTL
	Ads []creative.AdUse
}

// List devuelve los archivos de la carpeta ("" = todas), del más nuevo al más
// viejo. Si Meta no responde por un anuncio, su estado queda vacío.
func (s *Service) List(ctx context.Context, prefix string) ([]Listed, error) {
	const op = "creativeapp.List"
	if err := creative.ValidatePrefix(prefix); err != nil {
		return nil, invalid(op, err)
	}
	objs, err := s.objects.List(ctx, creative.NormalizePrefix(prefix))
	if err != nil {
		return nil, err
	}
	usedBy, err := s.store.CreativeAds(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Listed, 0, len(objs))
	for _, o := range objs {
		url, err := s.objects.PresignGet(ctx, o.Key, ViewURLTTL)
		if err != nil {
			return nil, err
		}
		uses, _ := s.adUses(ctx, usedBy[o.Key])
		out = append(out, Listed{Object: o, URL: url, Ads: uses})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastModified.After(out[j].LastModified) })
	return out, nil
}

// Proposal es el pedido de borrado y si ya existía.
type Proposal struct {
	creative.Deletion
	// AlreadyPending: el archivo ya tenía un pedido pendiente y se devuelve
	// ese, con su motivo original, en vez de crear otro.
	AlreadyPending bool
}

// ProposeDelete guarda el pedido de borrar un archivo. No borra nada: lo
// borra Franco con su código. Rechaza si un anuncio activo lo usa. Si el
// archivo ya tiene un pedido pendiente, devuelve ese.
func (s *Service) ProposeDelete(ctx context.Context, key, reason string) (Proposal, error) {
	const op = "creativeapp.ProposeDelete"
	if err := creative.ValidateKey(key); err != nil {
		return Proposal{}, invalid(op, err)
	}
	obj, err := s.objects.Stat(ctx, key)
	if err != nil {
		return Proposal{}, err
	}
	d, err := creative.NewDeletion(obj, reason, s.now())
	if err != nil {
		return Proposal{}, invalid(op, err)
	}
	if err := s.checkNotInUse(ctx, op, key); err != nil {
		return Proposal{}, err
	}
	if err := s.releaseExpired(ctx, key); err != nil {
		return Proposal{}, err
	}
	saved, err := s.store.CreateCreativeDeletion(ctx, d)
	if errors.Is(err, creative.ErrAlreadyProposed) {
		return s.pending(ctx, op, key)
	}
	if err != nil {
		return Proposal{}, err
	}
	return Proposal{Deletion: saved}, nil
}

// pending devuelve el pedido pendiente del archivo.
func (s *Service) pending(ctx context.Context, op, key string) (Proposal, error) {
	d, ok, err := s.store.PendingCreativeDeletion(ctx, key)
	if err != nil {
		return Proposal{}, err
	}
	if !ok {
		// Se resolvió entre el intento y la lectura: que Duet vuelva a proponer.
		return Proposal{}, invalid(op, fmt.Errorf("%w: se acaba de resolver, proponelo de nuevo", creative.ErrAlreadyProposed))
	}
	return Proposal{Deletion: d, AlreadyPending: true}, nil
}

// Get lee un pedido (para la página de aprobación).
func (s *Service) Get(ctx context.Context, id int64) (creative.Deletion, error) {
	return s.store.GetCreativeDeletion(ctx, id)
}

// ViewURL es un link firmado para ver el archivo antes de aprobar.
func (s *Service) ViewURL(ctx context.Context, key string) (string, error) {
	return s.objects.PresignGet(ctx, key, ViewURLTTL)
}

// Approve verifica el código de Franco y borra el archivo. Antes de gastar el
// código revisa el estado, el vencimiento y que ningún anuncio activo lo use.
func (s *Service) Approve(ctx context.Context, id int64, proof string) (creative.Deletion, error) {
	const op = "creativeapp.Approve"
	d, err := s.store.GetCreativeDeletion(ctx, id)
	if err != nil {
		return creative.Deletion{}, err
	}
	if d.Status != creative.StatusPending {
		return d, invalid(op, creative.ErrNotPending)
	}
	if d.Expired(s.now()) {
		_ = s.store.UpdateCreativeDeletion(ctx, d.WithStatus(creative.StatusExpired, "nadie lo aprobó en 48 horas"), creative.StatusPending)
		return d, invalid(op, creative.ErrExpired)
	}
	if err := s.checkNotInUse(ctx, op, d.Key); err != nil {
		return d, err
	}
	identity, err := s.verifier.Verify(ctx, registryapp.ApprovalRequest{
		Action: ActionApproveDeletion, SubjectID: id, ApprovedBy: "página de aprobación", Proof: proof})
	if err != nil {
		return d, err
	}
	if identity == "" {
		return d, registryapp.ErrApprovalUnverified
	}
	at := s.now()
	d.ApprovedBy, d.ApprovedAt = identity, &at
	// Con el código ya gastado, el borrado sigue aunque Franco cierre la página.
	return s.delete(context.WithoutCancel(ctx), d)
}

func (s *Service) delete(ctx context.Context, d creative.Deletion) (creative.Deletion, error) {
	if err := s.objects.Delete(ctx, d.Key); err != nil {
		return s.finish(ctx, d.WithStatus(creative.StatusFailed, "el bucket no lo borró: "+err.Error()))
	}
	done := d.WithStatus(creative.StatusDeleted, "")
	at := s.now()
	done.DeletedAt = &at
	return s.finish(ctx, done)
}

func (s *Service) finish(ctx context.Context, d creative.Deletion) (creative.Deletion, error) {
	if err := s.store.UpdateCreativeDeletion(ctx, d, creative.StatusPending); err != nil {
		return d, fmt.Errorf("el borrado quedó %s pero no se pudo guardar: %w", d.Status, err)
	}
	return d, nil
}

// checkNotInUse falla si un anuncio activo usa el archivo, o si no se pudo
// confirmar el estado de alguno en Meta (falla cerrado).
func (s *Service) checkNotInUse(ctx context.Context, op, key string) error {
	usedBy, err := s.store.CreativeAds(ctx)
	if err != nil {
		return err
	}
	uses, err := s.adUses(ctx, usedBy[key])
	if err != nil {
		return domain.NewError(domain.KindUpstream, op, fmt.Errorf("no se pudo confirmar en Meta que ningún anuncio activo lo use: %w", err))
	}
	if active := creative.ActiveAds(uses); len(active) > 0 {
		return invalid(op, fmt.Errorf("%w (anuncios %v)", creative.ErrInUse, active))
	}
	return nil
}

// adUses lee el estado de cada anuncio. Uno que Meta ya no tiene cuenta como
// borrado. Devuelve el primer error, pero completa la lista igual.
func (s *Service) adUses(ctx context.Context, adIDs []string) ([]creative.AdUse, error) {
	uses := make([]creative.AdUse, 0, len(adIDs))
	var firstErr error
	for _, id := range adIDs {
		ad, err := s.ads.GetAd(ctx, id)
		switch {
		case domain.KindOf(err) == domain.KindNotFound:
			uses = append(uses, creative.AdUse{AdID: id, Status: string(domain.CampaignDeleted)})
		case err != nil:
			uses = append(uses, creative.AdUse{AdID: id})
			if firstErr == nil {
				firstErr = err
			}
		default:
			uses = append(uses, creative.AdUse{AdID: id, Status: string(ad.Status), Active: ad.Status == domain.CampaignActive})
		}
	}
	return uses, firstErr
}

// releaseExpired marca vencido el pedido pendiente que pasó las 48 horas,
// para que se pueda proponer otro.
func (s *Service) releaseExpired(ctx context.Context, key string) error {
	d, ok, err := s.store.PendingCreativeDeletion(ctx, key)
	if err != nil || !ok || !d.Expired(s.now()) {
		return err
	}
	return s.store.UpdateCreativeDeletion(ctx, d.WithStatus(creative.StatusExpired, "nadie lo aprobó en 48 horas"), creative.StatusPending)
}

func invalid(op string, err error) error { return domain.NewError(domain.KindInvalidInput, op, err) }
