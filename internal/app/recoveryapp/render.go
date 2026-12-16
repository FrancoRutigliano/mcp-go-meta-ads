package recoveryapp

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"strings"
	"unicode/utf8"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// La plantilla es fija y la arma el servidor (DECISIONES.md #47): Duet sólo
// escribe el asunto y el texto, que se escapan como texto común.
//
//go:embed templates/mail.html.tmpl
var templateFS embed.FS

var mailTmpl = template.Must(template.ParseFS(templateFS, "templates/mail.html.tmpl"))

const (
	// defaultStoreName va en el encabezado si no hay logo.
	defaultStoreName = "Más Hats"
	preheaderRunes   = 110
)

// Message es el mail armado: HTML, texto alternativo y el contenido del HTML
// para mostrarlo dentro de la página de aprobación.
type Message struct {
	HTML    string
	Text    string
	Preview template.HTML
}

type mailView struct {
	Subject, Preheader, Greeting string
	StoreName, LogoURL           string
	Paragraphs                   [][]string
	Items                        []itemView
	Subtotal, Shipping, Total    string
	CheckoutURL, UnsubscribeURL  string
	Coupon                       *couponView
}

type itemView struct {
	Name, Variant, Price, ImageURL string
	Quantity                       int
}

// Render arma el mail que va a salir. Es el mismo para la vista previa y para
// el envío: lo que Franco aprueba es lo que llega.
func (s *Service) Render(e recovery.Email) (Message, error) {
	v := s.view(e)
	var content, full bytes.Buffer
	if err := mailTmpl.ExecuteTemplate(&content, "content", v); err != nil {
		return Message{}, fmt.Errorf("armar el mail %d: %w", e.ID, err)
	}
	if err := mailTmpl.ExecuteTemplate(&full, "mail", v); err != nil {
		return Message{}, fmt.Errorf("armar el mail %d: %w", e.ID, err)
	}
	// content sale de html/template: ya está escapado.
	return Message{HTML: full.String(), Text: plainText(e, v), Preview: template.HTML(content.String())}, nil //nolint:gosec
}

// Preview es el contenido del mail para mostrarlo en la página de aprobación.
func (s *Service) Preview(e recovery.Email) (template.HTML, error) {
	m, err := s.Render(e)
	return m.Preview, err
}

func (s *Service) view(e recovery.Email) mailView {
	paragraphs := splitParagraphs(e.Body)
	v := mailView{
		Subject: e.Subject, Greeting: greeting(e.ContactName),
		StoreName: s.cfg.storeName(), LogoURL: s.cfg.LogoURL, Paragraphs: paragraphs,
		Total:       domain.Money{Cents: e.CheckoutTotal}.PesosText(),
		CheckoutURL: e.CheckoutURL, UnsubscribeURL: s.links.Unsubscribe(e.ID),
		Coupon: s.couponFor(e),
	}
	if len(paragraphs) > 0 {
		v.Preheader = truncate(strings.Join(paragraphs[0], " "), preheaderRunes)
	}
	if e.CheckoutShipping > 0 {
		v.Subtotal = domain.Money{Cents: e.CheckoutSubtotal}.PesosText()
		v.Shipping = domain.Money{Cents: e.CheckoutShipping}.PesosText()
	}
	for _, it := range e.Items {
		v.Items = append(v.Items, itemView{
			Name: it.Name, Variant: it.Variant, ImageURL: it.ImageURL, Quantity: it.Quantity,
			Price: domain.Money{Cents: it.Price.Cents * int64(max(it.Quantity, 1))}.PesosText(),
		})
	}
	return v
}

// plainText es la versión sin diseño: la leen los programas que no muestran
// HTML y ayuda a que el mail no caiga en spam.
func plainText(e recovery.Email, v mailView) string {
	var b strings.Builder
	b.WriteString(v.Greeting + "\n\n" + e.Body + "\n\n")
	if c := v.Coupon; c != nil {
		fmt.Fprintf(&b, "Tu cupón de %s de descuento: %s. Ya está aplicado en tu carrito y vale hasta el %s.\n\n", c.Percent, c.Code, c.Until)
	}
	b.WriteString("Lo que dejaste en tu carrito:\n")
	for _, it := range v.Items {
		line := "- " + it.Name
		if it.Variant != "" {
			line += " (" + it.Variant + ")"
		}
		fmt.Fprintf(&b, "%s x%d: %s\n", line, it.Quantity, it.Price)
	}
	if v.Shipping != "" {
		b.WriteString("Subtotal: " + v.Subtotal + "\nEnvío: " + v.Shipping + "\n")
	}
	b.WriteString("Total: " + v.Total + "\n\nTerminá tu compra acá: " + e.CheckoutURL)
	b.WriteString(unsubscribeFooter + v.UnsubscribeURL)
	return b.String()
}

// greeting usa el primer nombre del contacto, si lo hay.
func greeting(contactName string) string {
	if first := strings.Fields(contactName); len(first) > 0 {
		return "¿Te olvidaste de algo, " + first[0] + "?"
	}
	return "¿Te olvidaste de algo?"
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
