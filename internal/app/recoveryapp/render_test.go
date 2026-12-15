package recoveryapp

import (
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

func designedEmail() recovery.Email {
	return recovery.Email{ID: 3, To: "ana@example.com", ContactName: "Ana María Pérez", Subject: "Tu gorro te espera",
		Body:        "Lo dejamos <guardado> para vos.\nCualquier duda, escribinos.\n\nSegundo párrafo.",
		CheckoutURL: cartURL, CheckoutSubtotal: 3490000, CheckoutShipping: 1300000, CheckoutTotal: 4790000,
		Items: []recovery.Item{
			{Name: "Gorro Roma", Variant: "M / Visón", Quantity: 2, Price: domain.Money{Cents: 1745000}, ImageURL: "https://cdn.example/gorro.jpg"},
			{Name: "Aros", Quantity: 1},
		}}
}

func TestRender_HTMLHasLogoGreetingProductsTotalsButtonAndUnsubscribe(t *testing.T) {
	r := newRig(t)
	r.svc.cfg.LogoURL = "https://cdn.example/logo.png"

	m, err := r.svc.Render(designedEmail())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`src="https://cdn.example/logo.png"`, "¿Te olvidaste de algo, Ana?",
		"Lo dejamos &lt;guardado&gt; para vos.<br>Cualquier duda, escribinos.", "<p style=\"margin:0 0 14px;\">Segundo párrafo.</p>",
		`src="https://cdn.example/gorro.jpg"`, "Gorro Roma", "M / Visón", "Cantidad: 2", "34.900 pesos",
		"Subtotal", "Envío", "13.000 pesos", "47.900 pesos", `href="` + cartURL + `"`, "Terminar mi compra",
		`href="https://mcp.example/baja?id=3"`, "<title>Tu gorro te espera</title>",
	} {
		if !strings.Contains(m.HTML, want) {
			t.Errorf("falta %q en el HTML", want)
		}
	}
	if strings.Contains(m.HTML, "<guardado>") {
		t.Error("el texto de Duet no se escapó")
	}
	if strings.Contains(string(m.Preview), "<html") || !strings.Contains(string(m.Preview), "Terminar mi compra") {
		t.Error("la vista previa es el contenido, sin el documento")
	}
}

func TestRender_TextVersionHasEverythingInPesos(t *testing.T) {
	m, err := newRig(t).svc.Render(designedEmail())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"¿Te olvidaste de algo, Ana?", "Lo dejamos <guardado> para vos.", "- Gorro Roma (M / Visón) x2: 34.900 pesos",
		"- Aros x1: 0 pesos", "Subtotal: 34.900 pesos", "Envío: 13.000 pesos", "Total: 47.900 pesos",
		"Terminá tu compra acá: " + cartURL, "date de baja acá: https://mcp.example/baja?id=3",
	} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("falta %q en el texto:\n%s", want, m.Text)
		}
	}
}

func TestRender_WithoutLogoNameOrShipping(t *testing.T) {
	e := designedEmail()
	e.ContactName, e.CheckoutShipping = " ", 0
	m, err := newRig(t).svc.Render(e)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.HTML, "¿Te olvidaste de algo?") || !strings.Contains(m.HTML, "Más Hats</div>") {
		t.Error("sin nombre ni logo: saludo genérico y el nombre de la tienda")
	}
	if strings.Contains(m.HTML, "Envío") || strings.Contains(m.Text, "Subtotal") {
		t.Error("sin envío no se muestra el desglose")
	}
}

func TestSplitParagraphsAndTruncate(t *testing.T) {
	got := splitParagraphs("a\r\n b \n\n\n\nc\n")
	if len(got) != 2 || got[0][1] != "b" || got[1][0] != "c" {
		t.Fatalf("párrafos = %q", got)
	}
	if truncate("ñandú", 3) != "ña…" || truncate("ok", 3) != "ok" {
		t.Error("truncate cuenta runas")
	}
}
