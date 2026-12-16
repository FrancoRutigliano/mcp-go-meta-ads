package purchasemailapp

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/purchasemail"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// La plantilla HTML es fija y la arma el servidor, como la del mail de
// carrito: Duet sólo escribe el asunto y el texto, que se escapan.
//
//go:embed templates/purchase.html.tmpl
var templateFS embed.FS

var mailTmpl = template.Must(template.ParseFS(templateFS, "templates/purchase.html.tmpl"))

const (
	preheaderRunes    = 110
	unsubscribeFooter = "\n\n--\nSi no querés recibir más mails de Más Hats, date de baja acá: "
)

// Message es el mail armado: HTML, texto alternativo y el contenido para la
// página de aprobación.
type Message struct {
	HTML    string
	Text    string
	Preview template.HTML
}

type mailView struct {
	Subject, Preheader, Greeting string
	StoreName, LogoURL, StoreURL string
	OrderNumber                  string
	Paragraphs                   [][]string
	Items                        []itemView
	Total                        string
	Coupon                       couponView
	UnsubscribeURL               string
}

type itemView struct {
	Name, Variant, Price, ImageURL string
	Quantity                       int
}

type couponView struct {
	Code, Percent, Until string
}

// Render arma el mail de m con la plantilla t. Sin cupón creado todavía
// (vista previa) muestra el primer código posible.
func (s *Service) Render(m purchasemail.Mail, t purchasemail.Template) (Message, error) {
	v := s.view(m, t)
	var content, full bytes.Buffer
	if err := mailTmpl.ExecuteTemplate(&content, "content", v); err != nil {
		return Message{}, fmt.Errorf("armar el mail post compra: %w", err)
	}
	if err := mailTmpl.ExecuteTemplate(&full, "mail", v); err != nil {
		return Message{}, fmt.Errorf("armar el mail post compra: %w", err)
	}
	// content sale de html/template: ya está escapado.
	return Message{HTML: full.String(), Text: plainText(t, v), Preview: template.HTML(content.String())}, nil //nolint:gosec
}

// Preview es la plantilla t aplicada a un pedido de ejemplo, para la página
// de aprobación: cada cliente ve su nombre, sus productos y su cupón.
func (s *Service) Preview(t purchasemail.Template) (template.HTML, error) {
	m, err := s.Render(SampleMail(), t)
	return m.Preview, err
}

// SampleMail es el pedido de ejemplo de la vista previa.
func SampleMail() purchasemail.Mail {
	return purchasemail.Mail{
		OrderID: 1234, OrderNumber: 1234, ContactName: "María Gómez", Total: 5_890_000,
		Items: []recovery.Item{{Name: "Producto de ejemplo", Variant: "M / Negro", Quantity: 1, Price: domain.Money{Cents: 5_890_000}}},
	}
}

func (s *Service) view(m purchasemail.Mail, t purchasemail.Template) mailView {
	paragraphs := splitParagraphs(t.Body)
	code := m.CouponCode
	if code == "" {
		code = m.CouponCodes()[0]
	}
	c := purchasemail.NewCoupon(code, s.couponFrom(m))
	v := mailView{
		Subject: t.Subject, Greeting: greeting(m.ContactName), StoreName: s.cfg.StoreName, LogoURL: s.cfg.LogoURL,
		StoreURL: s.cfg.StoreURL, Paragraphs: paragraphs, Total: domain.Money{Cents: m.Total}.PesosText(),
		Coupon:         couponView{Code: c.Code, Percent: strconv.Itoa(c.Percent) + " %", Until: c.EndDate.Format("02/01")},
		UnsubscribeURL: s.unsubscribeURL(m),
	}
	if m.OrderNumber > 0 {
		v.OrderNumber = strconv.FormatInt(m.OrderNumber, 10)
	}
	if len(paragraphs) > 0 {
		v.Preheader = truncate(strings.Join(paragraphs[0], " "), preheaderRunes)
	}
	for _, it := range m.Items {
		v.Items = append(v.Items, itemView{
			Name: it.Name, Variant: it.Variant, ImageURL: it.ImageURL, Quantity: it.Quantity,
			Price: domain.Money{Cents: it.Price.Cents * int64(max(it.Quantity, 1))}.PesosText(),
		})
	}
	return v
}

// couponFrom: el cupón vale desde que sale el mail (o desde hoy en la vista previa).
func (s *Service) couponFrom(m purchasemail.Mail) time.Time {
	if !m.CreatedAt.IsZero() {
		return m.CreatedAt.In(s.loc)
	}
	return s.now().In(s.loc)
}

func (s *Service) unsubscribeURL(m purchasemail.Mail) string {
	if m.ID == 0 || s.d.Links == nil {
		return "#"
	}
	return s.d.Links.PurchaseUnsubscribe(m.ID)
}

// plainText es la versión sin diseño.
func plainText(t purchasemail.Template, v mailView) string {
	var b strings.Builder
	b.WriteString(v.Greeting + "\n\n" + t.Body + "\n\n")
	fmt.Fprintf(&b, "Tu cupón de %s para la próxima compra: %s. Vale hasta el %s y se usa una sola vez.\n\n",
		v.Coupon.Percent, v.Coupon.Code, v.Coupon.Until)
	b.WriteString("Tu pedido")
	if v.OrderNumber != "" {
		b.WriteString(" #" + v.OrderNumber)
	}
	b.WriteString(":\n")
	for _, it := range v.Items {
		line := "- " + it.Name
		if it.Variant != "" {
			line += " (" + it.Variant + ")"
		}
		fmt.Fprintf(&b, "%s x%d: %s\n", line, it.Quantity, it.Price)
	}
	b.WriteString("Total: " + v.Total + "\n\nVolvé a la tienda: " + v.StoreURL)
	b.WriteString(unsubscribeFooter + v.UnsubscribeURL)
	return b.String()
}

// greeting usa el primer nombre, si lo hay.
func greeting(contactName string) string {
	if first := strings.Fields(contactName); len(first) > 0 {
		return "¡Gracias por tu compra, " + first[0] + "!"
	}
	return "¡Gracias por tu compra!"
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
