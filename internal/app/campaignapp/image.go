package campaignapp

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
)

// Images es el bucket privado donde están las imágenes principales de los
// mails (las sube Franco a uploads/ con /subir).
type Images interface {
	Stat(ctx context.Context, key string) (creative.Object, error)
	Get(ctx context.Context, key string) (io.ReadCloser, creative.Object, error)
}

// errNoBucket: una versión trae imagen y el bucket no está conectado.
var errNoBucket = fmt.Errorf("%w: el bucket de archivos no está conectado: el mail no puede llevar imagen", mailcampaign.ErrInvalid)

// checkImages revisa que la imagen de cada versión esté en el bucket, sea
// .jpg, .png o .gif y no pese de más. Un archivo que no está o que no sirve
// es entrada inválida; una falla del bucket, no.
func (s *Service) checkImages(ctx context.Context, c mailcampaign.Campaign) error {
	const op = "campaignapp.checkImages"
	for _, v := range c.Versions {
		if !v.HasImage() {
			continue
		}
		if s.d.Images == nil {
			return invalid(op, errNoBucket)
		}
		obj, err := s.d.Images.Stat(ctx, v.ImageKey)
		switch {
		case domain.KindOf(err) == domain.KindNotFound:
			return invalid(op, fmt.Errorf("%w: la imagen %s no está en el bucket: subila con /subir", mailcampaign.ErrInvalid, v.ImageKey))
		case err != nil:
			return fmt.Errorf("revisar la imagen %s: %w", v.ImageKey, err)
		}
		if err := mailcampaign.CheckImageObject(v.ImageKey, obj.ContentType, obj.Size); err != nil {
			return invalid(op, err)
		}
	}
	return nil
}

// imageGone dice por qué la imagen de la versión ya no sirve para mandar
// (borrada o cambiada); vacío si está bien. Una falla del bucket vuelve
// como error, para reintentar en la próxima pasada.
func (s *Service) imageGone(ctx context.Context, v mailcampaign.Version) (string, error) {
	if !v.HasImage() {
		return "", nil
	}
	err := s.checkImages(ctx, mailcampaign.Campaign{Versions: []mailcampaign.Version{v}})
	switch {
	case err == nil:
		return "", nil
	case domain.KindOf(err) == domain.KindInvalidInput:
		return "se frenó sola: la imagen de la versión " + v.Label + " ya no está en el bucket o no sirve", nil
	default:
		return "", err
	}
}

// imageURL es el link público de la imagen de la versión v; vacío si no
// lleva imagen o no hay links.
func (s *Service) imageURL(c mailcampaign.Campaign, v mailcampaign.Version) string {
	if !v.HasImage() || s.d.Links == nil {
		return ""
	}
	return s.d.Links.CampaignImage(c.ID, v.Label, mailcampaign.ImageToken(v.ImageKey))
}

// errNoImage: el link no es de la imagen de una campaña.
var errNoImage = errors.New("la imagen no existe")

// Image abre la imagen principal de la versión label de una campaña, para
// el link público que va en el mail. Sólo sirve imágenes de campañas, con
// la marca de la imagen que tiene hoy: nunca otro archivo del bucket.
func (s *Service) Image(ctx context.Context, campaignID int64, label, token string) (io.ReadCloser, creative.Object, error) {
	const op = "campaignapp.Image"
	notFound := domain.NewError(domain.KindNotFound, op, errNoImage)
	c, err := s.d.Store.GetMailCampaign(ctx, campaignID)
	if domain.KindOf(err) == domain.KindNotFound {
		return nil, creative.Object{}, notFound
	}
	if err != nil {
		return nil, creative.Object{}, err
	}
	v, ok := c.Version(label)
	if !ok || !v.HasImage() || token != mailcampaign.ImageToken(v.ImageKey) || s.d.Images == nil {
		return nil, creative.Object{}, notFound
	}
	body, obj, err := s.d.Images.Get(ctx, v.ImageKey)
	if domain.KindOf(err) == domain.KindNotFound {
		return nil, creative.Object{}, notFound
	}
	if err != nil {
		return nil, creative.Object{}, err
	}
	if err := mailcampaign.CheckImageObject(v.ImageKey, obj.ContentType, obj.Size); err != nil {
		_ = body.Close()
		return nil, creative.Object{}, notFound
	}
	return body, obj, nil
}
