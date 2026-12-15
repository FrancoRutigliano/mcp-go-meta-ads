package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/domain/store"
)

type fakeProducts struct{ product store.Product }

func (f *fakeProducts) Product(context.Context, int64) (store.Product, error) { return f.product, nil }

func sellableProduct() store.Product {
	stock := 3
	return store.Product{ID: 77, Name: "Capelina Riviera", Published: true, URL: "https://www.mashats.com.ar/productos/capelina",
		ImageURL: "//cdn.tiendanube.com/capelina.jpg", Variants: []store.Variant{{ID: 1, Stock: &stock}}}
}

type fakeObjects struct {
	keys      map[string]int64
	presigned []string
}

func (f *fakeObjects) Put(context.Context, string, io.Reader, int64, string) error { return nil }
func (f *fakeObjects) Delete(context.Context, string) error                        { return nil }
func (f *fakeObjects) List(context.Context, string) ([]creative.Object, error)     { return nil, nil }
func (f *fakeObjects) Stat(_ context.Context, key string) (creative.Object, error) {
	size, ok := f.keys[key]
	if !ok {
		return creative.Object{}, creative.ErrNotFound
	}
	return creative.Object{Key: key, Size: size}, nil
}
func (f *fakeObjects) Get(ctx context.Context, key string) (io.ReadCloser, creative.Object, error) {
	obj, err := f.Stat(ctx, key)
	return io.NopCloser(bytes.NewReader([]byte("IMG"))), obj, err
}
func (f *fakeObjects) PresignGet(_ context.Context, key string, _ time.Duration) (string, error) {
	f.presigned = append(f.presigned, key)
	return "https://bucket/" + key + "?firma", nil
}

type fakeImages struct{ urls []string }

func (f *fakeImages) Fetch(_ context.Context, url string, _ int64) ([]byte, error) {
	f.urls = append(f.urls, url)
	return []byte("JPEG"), nil
}

type fakeLinker struct{ links []string }

func (f *fakeLinker) LinkCreativeAd(_ context.Context, key, adID string) error {
	f.links = append(f.links, key+"->"+adID)
	return nil
}

func newAdReq(media string) domain.NewAdRequest {
	return domain.NewAdRequest{AdSetID: "201", ProductID: 77, Media: media, PrimaryText: "Sol sin drama", Headline: "Capelina Riviera"}
}

type newAdEnv struct {
	reader   *fakeReader
	products *fakeProducts
	objects  *fakeObjects
	images   *fakeImages
	linker   *fakeLinker
	writer   *fakeWriter
	gate     *allowGate
	props    *memstore.Store
}

func newNewAdEnv() *newAdEnv {
	return &newAdEnv{
		reader: &fakeReader{adSet: adSetWith(domain.CampaignPaused, nil)}, products: &fakeProducts{product: sellableProduct()},
		objects: &fakeObjects{keys: map[string]int64{"final/13/final.mp4": 3_000_000, "videos/9/foto.jpg": 200_000}},
		images:  &fakeImages{}, linker: &fakeLinker{}, writer: &fakeWriter{newAdID: "120000000000400"}, gate: &allowGate{},
		props: memstore.New(),
	}
}

func (e *newAdEnv) propose(t *testing.T, media string) domain.Proposal {
	t.Helper()
	p, err := NewProposeNewAd(e.reader, e.props, e.products, e.objects).Execute(context.Background(), newAdReq(media))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *newAdEnv) confirm(p domain.Proposal) (domain.Proposal, error) {
	uc := NewConfirmProposal(e.props, e.reader, e.writer, e.gate, nil).WithNewAds(NewAdSetup{
		PageID: "105233628432336", InstagramUserID: "17841405909592685", Products: e.products, Objects: e.objects,
		Images: e.images, Linker: e.linker, VideoPoll: time.Millisecond, VideoMaxWait: 50 * time.Millisecond,
	})
	return uc.Execute(context.Background(), p.ID, 9, "franco")
}

func TestProposeNewAd_FillsProductLinkAndSaves(t *testing.T) {
	e := newNewAdEnv()

	p := e.propose(t, "")

	d := p.NewAd
	if p.Kind != domain.ProposalNewAd || p.TargetID() != "201" || p.CampaignID != "101" || d == nil {
		t.Fatalf("propuesta = %+v", p)
	}
	if d.Request.Link != "https://www.mashats.com.ar/productos/capelina" || d.Request.Media != domain.MediaFromStore ||
		d.Kind != domain.MediaImage || d.ProductImageURL != "https://cdn.tiendanube.com/capelina.jpg" {
		t.Fatalf("borrador = %+v", d)
	}
}

func TestProposeNewAd_Rejects(t *testing.T) {
	noStock := sellableProduct()
	zero := 0
	noStock.Variants[0].Stock = &zero
	noImage := sellableProduct()
	noImage.ImageURL = ""
	cases := []struct {
		name    string
		mutate  func(*newAdEnv)
		media   string
		wantErr error
	}{
		{"sin stock", func(e *newAdEnv) { e.products.product = noStock }, "", domain.ErrProductNotSellable},
		{"sin foto", func(e *newAdEnv) { e.products.product = noImage }, "", domain.ErrNoProductImage},
		{"video sin miniatura", func(e *newAdEnv) { e.products.product = noImage }, "final/13/final.mp4", domain.ErrNoProductImage},
		{"no está en el bucket", nil, "final/99/final.mp4", creative.ErrNotFound},
		{"clave fuera de las carpetas", nil, "../x.jpg", creative.ErrInvalidKey},
		{"conjunto archivado", func(e *newAdEnv) { e.reader.adSet = adSetWith(domain.CampaignArchived, nil) }, "", domain.ErrNotEditable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newNewAdEnv()
			if tc.mutate != nil {
				tc.mutate(e)
			}
			_, err := NewProposeNewAd(e.reader, e.props, e.products, e.objects).Execute(context.Background(), newAdReq(tc.media))
			if !errors.Is(err, tc.wantErr) || domain.KindOf(err) != domain.KindInvalidInput {
				t.Fatalf("err = %v (kind %s)", err, domain.KindOf(err))
			}
		})
	}
}

func TestConfirmNewAd_ProductPhotoCreatesPausedAdWithStockCheck(t *testing.T) {
	e := newNewAdEnv()
	p := e.propose(t, "")

	done, err := e.confirm(p)

	if err != nil {
		t.Fatal(err)
	}
	c := e.gate.last
	if c.Type != registry.TypeNewAd || c.TargetID != "201" || c.ProductID != "77" || c.Cost.Cents != 0 || c.ReducesSpend ||
		len(c.Variables) != 1 || c.Variables[0] != registry.VariableCreative || c.MainValue != p.NewAd.Request.MainValue() {
		t.Fatalf("cambio para los frenos = %+v", c)
	}
	ad := e.writer.gotNewAd
	if ad.ImageHash != "hash-mcp-77.jpg" || ad.VideoID != "" || ad.PageID != "105233628432336" || ad.Link != p.NewAd.Request.Link {
		t.Fatalf("anuncio = %+v", ad)
	}
	if done.ResultID != "120000000000400" || len(e.images.urls) != 1 || len(e.linker.links) != 0 {
		t.Fatalf("resultado %q, fotos %v, vínculos %v", done.ResultID, e.images.urls, e.linker.links)
	}
}

func TestConfirmNewAd_BucketVideoWaitsAndLinksFile(t *testing.T) {
	e := newNewAdEnv()
	e.writer.videoStates = []string{"processing", "ready"}
	p := e.propose(t, "final/13/final.mp4")

	if _, err := e.confirm(p); err != nil {
		t.Fatal(err)
	}
	ad := e.writer.gotNewAd
	if ad.VideoID != "990000000000001" || ad.ImageHash != "hash-mcp-77.jpg" {
		t.Fatalf("anuncio = %+v", ad)
	}
	if len(e.objects.presigned) != 1 || e.writer.videoURLs[0] != "https://bucket/final/13/final.mp4?firma" {
		t.Fatalf("video subido desde %v", e.writer.videoURLs)
	}
	if len(e.linker.links) != 1 || e.linker.links[0] != "final/13/final.mp4->120000000000400" {
		t.Fatalf("vínculos = %v", e.linker.links)
	}
}

func TestConfirmNewAd_BucketImageUploadsBytes(t *testing.T) {
	e := newNewAdEnv()
	p := e.propose(t, "videos/9/foto.jpg")

	if _, err := e.confirm(p); err != nil {
		t.Fatal(err)
	}
	if e.writer.gotNewAd.ImageHash != "hash-foto.jpg" || len(e.images.urls) != 0 || len(e.linker.links) != 1 {
		t.Fatalf("anuncio = %+v, fotos %v", e.writer.gotNewAd, e.images.urls)
	}
}

func TestConfirmNewAd_VideoNeverReadyReleasesWithoutCreating(t *testing.T) {
	e := newNewAdEnv()
	e.writer.videoStates = make([]string, 1000)
	for i := range e.writer.videoStates {
		e.writer.videoStates[i] = "processing"
	}
	p := e.propose(t, "final/13/final.mp4")

	_, err := e.confirm(p)

	if !errors.Is(err, domain.ErrVideoNotReady) || e.writer.gotNewAd.AdSetID != "" {
		t.Fatalf("err = %v, anuncio %+v", err, e.writer.gotNewAd)
	}
	if e.gate.released != 1 {
		t.Errorf("el anuncio no se creó: la reserva se libera (liberadas %d)", e.gate.released)
	}
}

func TestConfirmNewAd_ProductOutOfStockAtConfirmDoesNotWrite(t *testing.T) {
	e := newNewAdEnv()
	p := e.propose(t, "")
	zero := 0
	e.products.product.Variants[0].Stock = &zero

	_, err := e.confirm(p)

	if !errors.Is(err, domain.ErrProductNotSellable) || e.writer.calls != 0 {
		t.Fatalf("err = %v, llamadas %d", err, e.writer.calls)
	}
}

func TestConfirmNewAd_WithoutSetupDoesNotWrite(t *testing.T) {
	e := newNewAdEnv()
	p := e.propose(t, "")

	_, err := NewConfirmProposal(e.props, e.reader, e.writer, e.gate, nil).Execute(context.Background(), p.ID, 9, "franco")

	if err == nil || e.writer.calls != 0 || e.gate.released != 1 {
		t.Fatalf("err = %v, llamadas %d, liberadas %d", err, e.writer.calls, e.gate.released)
	}
}
