package app

import (
	"context"
	"fmt"
	"io"
	"path"
	"strconv"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/guards"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

const (
	// maxAdImageBytes es lo más que se sube como imagen de un anuncio.
	maxAdImageBytes = 30 << 20
	// videoURLTTL es lo que tiene Meta para bajar el video del bucket.
	videoURLTTL = time.Hour
	// Espera del procesamiento del video en Meta.
	defaultVideoPoll    = 5 * time.Second
	defaultVideoMaxWait = 3 * time.Minute
)

// ImageFetcher baja una imagen https (la foto del producto).
type ImageFetcher interface {
	Fetch(ctx context.Context, url string, maxBytes int64) ([]byte, error)
}

// CreativeLinker registra qué anuncio usa un archivo del bucket.
type CreativeLinker interface {
	LinkCreativeAd(ctx context.Context, key, adID string) error
}

// NewAdSetup es lo que necesita confirm_action para crear anuncios: la página
// y la cuenta de Instagram de la tienda, el bucket y cómo bajar la foto.
type NewAdSetup struct {
	PageID          string
	InstagramUserID string
	Products        ProductReader
	Objects         ports.ObjectStore // nil = sin bucket
	Images          ImageFetcher
	Linker          CreativeLinker // nil = no se registra
	VideoPoll       time.Duration
	VideoMaxWait    time.Duration
}

// WithNewAds habilita crear anuncios al confirmar.
func (uc *ConfirmProposal) WithNewAds(s NewAdSetup) *ConfirmProposal {
	if s.VideoPoll <= 0 {
		s.VideoPoll = defaultVideoPoll
	}
	if s.VideoMaxWait <= 0 {
		s.VideoMaxWait = defaultVideoMaxWait
	}
	uc.newAds = &s
	return uc
}

// newAdChange: el anuncio nace pausado (costo 0) pero no baja el gasto: pasa
// por el tope, el freno y el stock del producto. Se aprueba por el anuncio
// entero (DECISIONES.md #49).
func newAdChange(p domain.Proposal) (guards.Change, error) {
	if p.NewAd == nil {
		return guards.Change{}, domain.NewError(domain.KindInvalidInput, "app.ConfirmProposal", fmt.Errorf("la propuesta no trae el anuncio"))
	}
	return guards.Change{TargetID: p.TargetID(), Type: registry.TypeNewAd, MainValue: p.NewAd.Request.MainValue(),
		Variables: []registry.Variable{registry.VariableCreative}, ProductID: strconv.FormatInt(p.NewAd.Request.ProductID, 10)}, nil
}

// applyNewAd vuelve a revisar el conjunto, el producto y el archivo, sube la
// imagen o el video a Meta y crea el anuncio pausado.
func (uc *ConfirmProposal) applyNewAd(ctx context.Context, p domain.Proposal) (string, error) {
	const op = "app.ConfirmProposal"
	s := uc.newAds
	if s == nil {
		return "", notWritten(domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("crear anuncios no está configurado en el servidor")))
	}
	draft, err := loadNewAdDraft(ctx, uc.reader, s.Products, objectStat(s.Objects), p.NewAd.Request)
	if err != nil {
		return "", notWritten(err)
	}
	if draft.Request != p.NewAd.Request {
		return "", notWritten(domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("%w: el link del producto cambió desde la propuesta", domain.ErrInvalidNewAd)))
	}
	ad := domain.NewAd{AdSetID: draft.Request.AdSetID, Name: draft.AdName(), PageID: s.PageID, InstagramUserID: s.InstagramUserID,
		PrimaryText: draft.Request.PrimaryText, Headline: draft.Request.Headline, CTA: draft.Request.CTA, Link: draft.Request.Link}
	if ad.ImageHash, ad.VideoID, err = uc.uploadMedia(ctx, draft); err != nil {
		// Lo subido no se ve ni gasta: el anuncio no llegó a crearse.
		return "", notWritten(err)
	}
	adID, err := uc.writer.CreateAd(ctx, ad)
	if err != nil {
		return "", err
	}
	uc.linkCreative(ctx, draft, adID)
	return adID, nil
}

// uploadMedia sube la imagen (del bucket o del producto) o el video con la
// foto del producto de miniatura, y espera a que Meta procese el video.
func (uc *ConfirmProposal) uploadMedia(ctx context.Context, d domain.NewAdDraft) (imageHash, videoID string, err error) {
	s := uc.newAds
	name := fmt.Sprintf("mcp-%d", d.Request.ProductID)
	if d.Request.Media == domain.MediaFromStore || d.Kind == domain.MediaVideo {
		data, err := s.Images.Fetch(ctx, d.ProductImageURL, maxAdImageBytes)
		if err != nil {
			return "", "", fmt.Errorf("no se pudo bajar la foto del producto: %w", err)
		}
		if imageHash, err = uc.writer.UploadAdImage(ctx, name+path.Ext(d.ProductImageURL), data); err != nil {
			return "", "", err
		}
		if d.Kind == domain.MediaImage {
			return imageHash, "", nil
		}
	} else {
		data, err := readObject(ctx, s.Objects, d.Request.Media)
		if err != nil {
			return "", "", err
		}
		imageHash, err = uc.writer.UploadAdImage(ctx, path.Base(d.Request.Media), data)
		return imageHash, "", err
	}
	fileURL, err := s.Objects.PresignGet(ctx, d.Request.Media, videoURLTTL)
	if err != nil {
		return "", "", err
	}
	if videoID, err = uc.writer.UploadAdVideo(ctx, d.Request.Media, fileURL); err != nil {
		return "", "", err
	}
	return imageHash, videoID, uc.waitVideo(ctx, videoID)
}

// waitVideo consulta el procesamiento del video hasta que esté listo.
func (uc *ConfirmProposal) waitVideo(ctx context.Context, videoID string) error {
	s := uc.newAds
	deadline := time.Now().Add(s.VideoMaxWait)
	for {
		st, err := uc.writer.VideoStatus(ctx, videoID)
		if err != nil {
			return err
		}
		switch st {
		case "ready":
			return nil
		case "error":
			return domain.NewError(domain.KindInvalidInput, "app.ConfirmProposal", fmt.Errorf("meta no pudo procesar el video %s", videoID))
		}
		if time.Now().After(deadline) {
			return domain.NewError(domain.KindUpstream, "app.ConfirmProposal",
				fmt.Errorf("%w en %s (video %s): proponelo de nuevo en unos minutos", domain.ErrVideoNotReady, s.VideoMaxWait, videoID))
		}
		select {
		case <-ctx.Done():
			return domain.NewError(domain.KindUpstream, "app.ConfirmProposal", ctx.Err())
		case <-time.After(s.VideoPoll):
		}
	}
}

// linkCreative registra que el anuncio usa el archivo, para no borrarlo
// mientras esté activo. Si falla, el anuncio igual quedó creado: se avisa.
func (uc *ConfirmProposal) linkCreative(ctx context.Context, d domain.NewAdDraft, adID string) {
	s := uc.newAds
	if s.Linker == nil || d.Request.Media == domain.MediaFromStore {
		return
	}
	bg, cancel := detached(ctx)
	defer cancel()
	if err := s.Linker.LinkCreativeAd(bg, d.Request.Media, adID); err != nil {
		uc.audit.Error("no se pudo registrar qué anuncio usa el archivo del bucket", "clave", d.Request.Media, "anuncio_id", adID, "error", err)
	}
}

func readObject(ctx context.Context, objects ports.ObjectStore, key string) ([]byte, error) {
	if objects == nil {
		return nil, domain.NewError(domain.KindInvalidInput, "app.ConfirmProposal", fmt.Errorf("el bucket no está conectado"))
	}
	body, obj, err := objects.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	if obj.Size > maxAdImageBytes {
		return nil, domain.NewError(domain.KindInvalidInput, "app.ConfirmProposal", fmt.Errorf("la imagen pesa %s: el máximo es 30 MB", creative.SizeText(obj.Size)))
	}
	return io.ReadAll(io.LimitReader(body, maxAdImageBytes+1))
}

// objectStat evita pasar un ObjectStore nil como interfaz no nil.
func objectStat(o ports.ObjectStore) ObjectStat {
	if o == nil {
		return nil
	}
	return o
}
