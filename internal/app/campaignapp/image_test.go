package campaignapp

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
)

const (
	imgA = "uploads/20261218-a.jpg"
	imgB = "uploads/20261218-b.png"
)

// imageDraft es un mail solo con imagen y botón, como los de Perfit; A y B
// cambian la imagen (contenido).
func imageDraft() mailcampaign.Draft {
	d := subjectDraft()
	d.Variable = mailcampaign.VarContent
	d.ButtonText = "Quiero el mío"
	d.Versions = []mailcampaign.Version{
		{Subject: "Llegó el verano", ImageKey: imgA, ImageAlt: "Capelinas de verano", SendHour: 10},
		{Subject: "Llegó el verano", ImageKey: imgB, ImageAlt: "Capelinas de verano", SendHour: 10},
	}
	return d
}

func newImageEnv(t *testing.T) (*env, *fakeImages) {
	t.Helper()
	e := newEnv(t)
	imgs := &fakeImages{files: map[string]fakeImage{
		imgA: {contentType: "image/jpeg", data: "JPEG-A"},
		imgB: {contentType: "image/png", data: "PNG-B"},
	}}
	e.svc.d.Images = imgs
	return e, imgs
}

func TestProposeAcceptsAnImageOnlyMail(t *testing.T) {
	e, _ := newImageEnv(t)
	p := e.propose(t, imageDraft())
	if v := p.Campaign.Versions[0]; v.ImageKey != imgA || v.Body != "" || len(v.ProductIDs) != 0 {
		t.Fatalf("versión %+v", v)
	}
}

func TestProposeChecksTheImageInTheBucket(t *testing.T) {
	cases := map[string]func(imgs *fakeImages){
		"no está":    func(imgs *fakeImages) { delete(imgs.files, imgB) },
		"no es foto": func(imgs *fakeImages) { imgs.files[imgB] = fakeImage{contentType: "video/mp4", data: "x"} },
		"muy pesada": func(imgs *fakeImages) {
			imgs.files[imgB] = fakeImage{contentType: "image/png", size: mailcampaign.MaxImageBytes + 1}
		},
		"sin conexión": func(imgs *fakeImages) { imgs.err = errors.New("timeout") },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			e, imgs := newImageEnv(t)
			mutate(imgs)
			_, err := e.svc.Propose(context.Background(), imageDraft())
			if err == nil {
				t.Fatal("esperaba error")
			}
			if len(e.store.campaigns) != 0 {
				t.Fatal("no se guarda una campaña con la imagen mal")
			}
		})
	}
}

func TestProposeWithAnImageNeedsTheBucket(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.Propose(context.Background(), imageDraft()); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("sin bucket esperaba entrada inválida, vino %v", err)
	}
}

func TestTheImageIsAClickableBannerInTheMail(t *testing.T) {
	e, _ := newImageEnv(t)
	e.approve(t, imageDraft())
	e.now = time.Date(2026, 12, 21, 10, 5, 0, 0, art)
	if res, err := e.svc.Run(context.Background()); err != nil || res.Sent != 4 {
		t.Fatalf("Run: %+v %v", res, err)
	}
	a, b := e.mailer.sent[0], e.mailer.sent[2]
	imgURL := "https://srv/img-campana?c=1&amp;v=A&amp;k=" + mailcampaign.ImageToken(imgA)
	if !strings.Contains(a.HTML, `src="`+imgURL+`"`) || !strings.Contains(a.HTML, `alt="Capelinas de verano"`) {
		t.Fatalf("falta la imagen A en el mail:\n%s", a.HTML)
	}
	if !strings.Contains(b.HTML, "v=B&amp;k="+mailcampaign.ImageToken(imgB)) {
		t.Fatal("la mitad B lleva su propia imagen")
	}
	// La imagen lleva al mismo link marcado que el botón.
	link := `<a href="https://www.mashats.com.ar/verano?utm_campaign=campana-1&amp;utm_content=A&amp;utm_medium=email&amp;utm_source=mashats-mail"`
	if strings.Count(a.HTML, link) < 2 || !strings.Contains(a.HTML, "Quiero el mío") {
		t.Fatalf("la imagen y el botón tienen que llevar al link marcado:\n%s", a.HTML)
	}
	if strings.Contains(a.HTML, "¡Hola, Ana!") {
		t.Fatal("sin texto no va el saludo")
	}
	if !strings.Contains(a.Text, "Capelinas de verano") || !strings.Contains(a.Text, "Quiero el mío: https://") {
		t.Fatalf("el texto plano describe la imagen y lleva el link:\n%s", a.Text)
	}
}

func TestATextMailKeepsTheGreeting(t *testing.T) {
	e, _ := newImageEnv(t)
	d := imageDraft()
	d.Variable = mailcampaign.VarNone
	d.Versions = []mailcampaign.Version{{Subject: "Verano", Body: "Mirá lo nuevo.", ImageKey: imgA, ImageAlt: "Capelinas", SendHour: 10}}
	p := e.propose(t, d)
	prev, err := e.svc.Preview(context.Background(), p.Campaign)
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	html := string(prev[0].Body)
	if !strings.Contains(html, "¡Hola, María!") || !strings.Contains(html, "img-campana?c=1") {
		t.Fatalf("vista previa:\n%s", html)
	}
	if strings.Index(html, "img-campana") > strings.Index(html, "¡Hola, María!") {
		t.Fatal("la imagen va arriba del saludo")
	}
}

func TestRunStopsWhenTheImageWasDeleted(t *testing.T) {
	e, imgs := newImageEnv(t)
	c := e.approve(t, imageDraft())
	delete(imgs.files, imgA)
	e.now = time.Date(2026, 12, 21, 10, 5, 0, 0, art)
	res, err := e.svc.Run(context.Background())
	if err != nil || res.Sent != 0 || len(res.Stopped) != 1 || !strings.Contains(res.Stopped[0], "imagen") {
		t.Fatalf("Run: %+v %v", res, err)
	}
	if got, _ := e.svc.Get(context.Background(), c.ID); got.Status != mailcampaign.StatusStopped {
		t.Fatalf("estado %s", got.Status)
	}
}

func TestRunRetriesWhenTheBucketFails(t *testing.T) {
	e, imgs := newImageEnv(t)
	e.approve(t, imageDraft())
	imgs.err = errors.New("timeout")
	e.now = time.Date(2026, 12, 21, 10, 5, 0, 0, art)
	if _, err := e.svc.Run(context.Background()); err == nil {
		t.Fatal("una falla del bucket no frena la campaña: se reintenta")
	}
}

func TestApproveChecksTheImageBeforeTheCode(t *testing.T) {
	e, imgs := newImageEnv(t)
	p := e.propose(t, imageDraft())
	seen := e.tested(t, p.Campaign.ID)
	delete(imgs.files, imgB)
	if _, err := e.svc.Approve(context.Background(), p.Campaign.ID, "123456", seen); err == nil {
		t.Fatal("aprobó sin la imagen")
	}
	if len(e.verifier.got) != 0 {
		t.Fatal("el código no se gasta si la imagen no está")
	}
}

func TestImageServesOnlyTheCampaignImage(t *testing.T) {
	e, _ := newImageEnv(t)
	p := e.propose(t, imageDraft())
	ctx := context.Background()

	body, obj, err := e.svc.Image(ctx, p.Campaign.ID, "B", mailcampaign.ImageToken(imgB))
	if err != nil {
		t.Fatalf("Image: %v", err)
	}
	data, _ := io.ReadAll(body)
	_ = body.Close()
	if string(data) != "PNG-B" || obj.ContentType != "image/png" {
		t.Fatalf("imagen %q %q", data, obj.ContentType)
	}
	for name, call := range map[string]func() error{
		"otra marca": func() error {
			_, _, err := e.svc.Image(ctx, p.Campaign.ID, "B", mailcampaign.ImageToken(imgA))
			return err
		},
		"versión que no hay": func() error { _, _, err := e.svc.Image(ctx, p.Campaign.ID, "C", "x"); return err },
		"campaña que no hay": func() error { _, _, err := e.svc.Image(ctx, 99, "A", mailcampaign.ImageToken(imgA)); return err },
	} {
		if err := call(); domain.KindOf(err) != domain.KindNotFound {
			t.Fatalf("%s: esperaba no encontrada, vino %v", name, err)
		}
	}
}

func TestImageWithoutImageIsNotFound(t *testing.T) {
	e, _ := newImageEnv(t)
	p := e.propose(t, subjectDraft())
	if _, _, err := e.svc.Image(context.Background(), p.Campaign.ID, "A", ""); domain.KindOf(err) != domain.KindNotFound {
		t.Fatalf("err = %v", err)
	}
}
