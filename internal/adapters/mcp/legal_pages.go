package mcp

import (
	"net/http"
)

// Rutas públicas que Meta exige para publicar la app del MCP (DECISIONES.md #42).
const (
	PathPrivacyPolicy = "/privacidad"
	PathDataDeletion  = "/eliminacion-de-datos"
)

// legalPage sirve una página HTML fija, sólo por GET o HEAD.
func legalPage(body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(body))
	})
}

func legalPages() map[string]http.Handler {
	return map[string]http.Handler{
		PathPrivacyPolicy: legalPage(privacyPolicyHTML),
		PathDataDeletion:  legalPage(dataDeletionHTML),
	}
}

const legalStyle = `<style>body{font-family:system-ui,sans-serif;max-width:720px;margin:40px auto;padding:0 20px;line-height:1.6;color:#222}h1{font-size:1.6em}h2{font-size:1.15em;margin-top:1.6em}</style>`

const legalContact = `<p>Instagram: <a href="https://www.instagram.com/mas.hats">@mas.hats</a> · WhatsApp: <a href="https://wa.me/541165755523">+54 11 6575-5523</a> · Tienda: <a href="https://www.mashats.com.ar/">mashats.com.ar</a></p>`

const privacyPolicyHTML = `<!DOCTYPE html>
<html lang="es"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Política de privacidad · Más Hats Ads</title>` + legalStyle + `</head><body>
<h1>Política de privacidad</h1>
<p>Última actualización: 14 de diciembre de 2026.</p>
<p>Esta política describe cómo la aplicación <strong>Claude MCP Ads</strong>, de Más Hats, trata la información. La aplicación es una herramienta interna que usa Más Hats para administrar sus propias campañas en Meta Ads. No la usan clientes ni terceros, y no tiene inicio de sesión para el público.</p>
<h2>Qué información usa</h2>
<ul>
<li>Datos de la cuenta publicitaria de Más Hats en Meta: campañas, conjuntos de anuncios, anuncios, presupuestos y métricas de rendimiento.</li>
<li>Datos de ventas y stock de la tienda online de Más Hats en Tiendanube, para decidir qué promocionar.</li>
<li>Un registro de las recomendaciones y aprobaciones internas sobre esas campañas.</li>
</ul>
<h2>Qué información no usa</h2>
<p>La aplicación no recopila, guarda ni vende datos personales de usuarios de Facebook o Instagram, ni datos personales de clientes de la tienda. Las métricas que lee de Meta son agregadas.</p>
<h2>Para qué se usa</h2>
<p>Sólo para administrar y medir la publicidad de Más Hats. La información no se comparte con terceros, salvo los proveedores que hacen funcionar el servicio (Meta, Tiendanube y el servidor donde corre la aplicación).</p>
<h2>Conservación y seguridad</h2>
<p>El registro interno se guarda en una base de datos privada, con acceso restringido. Los cambios en Meta requieren la aprobación de Más Hats con un código personal.</p>
<h2>Eliminación de datos</h2>
<p>Ver las <a href="` + PathDataDeletion + `">instrucciones para eliminar datos</a>.</p>
<h2>Contacto</h2>` + legalContact + `
</body></html>`

const dataDeletionHTML = `<!DOCTYPE html>
<html lang="es"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Eliminación de datos · Más Hats Ads</title>` + legalStyle + `</head><body>
<h1>Eliminación de datos</h1>
<p>La aplicación <strong>Claude MCP Ads</strong> es una herramienta interna de Más Hats y no guarda datos personales de usuarios de Facebook o Instagram. Por eso no hay datos tuyos que borrar en ella.</p>
<p>Si igual querés pedir que revisemos o eliminemos cualquier información relacionada con vos, escribinos por alguno de estos canales indicando tu nombre y qué pedís. Respondemos y confirmamos la eliminación dentro de los 30 días.</p>
` + legalContact + `
<p>También podés quitar el acceso de cualquier aplicación a tu cuenta desde la configuración de Facebook, en <em>Configuración y privacidad → Configuración → Apps y sitios web</em>.</p>
<p><a href="` + PathPrivacyPolicy + `">Política de privacidad</a></p>
</body></html>`
