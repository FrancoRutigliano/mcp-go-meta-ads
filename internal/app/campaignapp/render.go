package campaignapp

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"html/template"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
)

// La plantilla HTML es fija, como la de los otros mails: Duet escribe el
// asunto y el texto, que se escapan; el servidor pone logo, saludo,
// productos, cupón, botón y baja.
//
//go:embed templates/campaign.html.tmpl
var templateFS embed.FS

var mailTmpl = template.Must(template.ParseFS(templateFS, "templates/campaign.html.tmpl"))

const (
	preheaderRunes    = 110
	unsubscribeFooter = "\n\n--\nSi no querés recibir más mails de Más Hats, date de baja acá: "
	// previewUntil va en la vista previa: la fecha del cupón se fija al aprobar.
	previewUntil = "la fecha que se fija al aprobar"
	sampleName   = "María"
)

// Message es el mail armado.
type Message struct {
	Subject string
	HTML    string
	Text    string
	Preview template.HTML // el cuerpo, para la página de aprobación
}

type mailView struct {
	Subject, Preheader, Greeting string
	StoreName, LogoURL, StoreURL string
	Paragraphs                   [][]string
	Image                        *imageView
	Products                     []ProductCard
	Coupon                       *couponView
	ButtonText, ButtonURL        string
	UnsubscribeURL               string
}

// imageView es la imagen principal: ocupa el ancho del mail y lleva al
// mismo link que el botón.
type imageView struct {
	URL, Alt, Link string
}

type couponView struct {
	Headline, Code, Until string
}

// render arma el mail de la versión v para r, con los productos que hoy
// tienen stock y los links marcados con la campaña y la mitad.
func (s *Service) render(c mailcampaign.Campaign, v mailcampaign.Version, cards []ProductCard, r mailcampaign.Recipient) (Message, error) {
	return s.renderFor(c, v, cards, r.FirstName, s.unsubscribeURL(r))
}

// renderFor arma el mail con un nombre y un link de baja dados (la prueba
// usa el nombre de ejemplo y su propio link de baja).
func (s *Service) renderFor(c mailcampaign.Campaign, v mailcampaign.Version, cards []ProductCard, firstName, unsubscribeURL string) (Message, error) {
	until := previewUntil
	if c.CouponEnd != nil {
		until = c.CouponEnd.Format("02/01")
	}
	view := s.view(c, v, cards, firstName, until)
	view.UnsubscribeURL = unsubscribeURL
	var content, full bytes.Buffer
	if err := mailTmpl.ExecuteTemplate(&content, "content", view); err != nil {
		return Message{}, fmt.Errorf("armar el mail de campaña: %w", err)
	}
	if err := mailTmpl.ExecuteTemplate(&full, "mail", view); err != nil {
		return Message{}, fmt.Errorf("armar el mail de campaña: %w", err)
	}
	// content sale de html/template: ya está escapado.
	return Message{Subject: view.Subject, HTML: full.String(), Text: plainText(view),
		Preview: template.HTML(content.String())}, nil //nolint:gosec
}

func (s *Service) view(c mailcampaign.Campaign, v mailcampaign.Version, cards []ProductCard, firstName, until string) mailView {
	body := mailcampaign.Personalize(v.Body, firstName)
	view := mailView{
		Subject: mailcampaign.Personalize(v.Subject, firstName), Greeting: greeting(firstName),
		StoreName: s.cfg.StoreName, LogoURL: s.cfg.LogoURL, StoreURL: s.tracked(s.cfg.StoreURL, c.ID, v.Label),
		Paragraphs: splitParagraphs(body), ButtonText: c.ButtonText, ButtonURL: s.tracked(c.ButtonURL, c.ID, v.Label),
		UnsubscribeURL: "#",
	}
	if u := s.imageURL(c, v); u != "" {
		view.Image = &imageView{URL: u, Alt: v.ImageAlt, Link: view.ButtonURL}
	}
	switch {
	case len(view.Paragraphs) > 0:
		view.Preheader = truncate(strings.Join(view.Paragraphs[0], " "), preheaderRunes)
	case view.Image != nil:
		// Sin texto, el mail es imagen y botón: no va el saludo solo.
		view.Greeting = ""
		view.Preheader = truncate(view.Image.Alt, preheaderRunes)
	}
	for _, card := range cards {
		card.URL = s.tracked(card.URL, c.ID, v.Label)
		if card.URL == "" {
			card.URL = view.ButtonURL
		}
		view.Products = append(view.Products, card)
	}
	switch v.Offer.Kind {
	case mailcampaign.OfferPercent:
		view.Coupon = &couponView{Headline: strconv.Itoa(v.Offer.Percent) + " % de descuento", Code: v.Offer.Code, Until: until}
	case mailcampaign.OfferFreeShipping:
		view.Coupon = &couponView{Headline: "Envío gratis", Code: v.Offer.Code, Until: until}
	}
	return view
}

// VersionPreview es una versión como la ve una clienta de ejemplo.
type VersionPreview struct {
	Label   string
	Subject string
	Body    template.HTML
}

// Preview arma cada versión para la página de aprobación, con los
// productos como están hoy.
func (s *Service) Preview(ctx context.Context, c mailcampaign.Campaign) ([]VersionPreview, error) {
	all, err := s.loadProducts(ctx, c)
	if err != nil {
		return nil, err
	}
	out := make([]VersionPreview, 0, len(c.Versions))
	for _, v := range c.Versions {
		cards, _ := cardsFor(v, all)
		m, err := s.render(c, v, cards, mailcampaign.Recipient{FirstName: sampleName})
		if err != nil {
			return nil, err
		}
		out = append(out, VersionPreview{Label: v.Label, Subject: m.Subject, Body: m.Preview})
	}
	return out, nil
}

func plainText(v mailView) string {
	var b strings.Builder
	if v.Greeting != "" {
		b.WriteString(v.Greeting + "\n\n")
	}
	if v.Image != nil {
		b.WriteString(v.Image.Alt + "\n\n")
	}
	for _, p := range v.Paragraphs {
		b.WriteString(strings.Join(p, "\n") + "\n\n")
	}
	if v.Coupon != nil {
		fmt.Fprintf(&b, "%s con el código %s. Vale hasta el %s y no se suma a otras promociones.\n\n",
			v.Coupon.Headline, v.Coupon.Code, v.Coupon.Until)
	}
	for _, p := range v.Products {
		line := "- " + p.Name
		if p.Price != "" {
			line += ": " + p.Price
		}
		b.WriteString(line + "\n  " + p.URL + "\n")
	}
	if len(v.Products) > 0 {
		b.WriteString("\n")
	}
	b.WriteString(v.ButtonText + ": " + v.ButtonURL)
	b.WriteString(unsubscribeFooter + v.UnsubscribeURL)
	return b.String()
}

func greeting(firstName string) string {
	if firstName == "" {
		return "¡Hola!"
	}
	return "¡Hola, " + firstName + "!"
}

// splitParagraphs corta el texto en párrafos (línea en blanco) y líneas.
func splitParagraphs(body string) [][]string {
	var out [][]string
	for _, block := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n\n") {
		var lines []string
		for _, l := range strings.Split(block, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				lines = append(lines, l)
			}
		}
		if len(lines) > 0 {
			out = append(out, lines)
		}
	}
	return out
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
