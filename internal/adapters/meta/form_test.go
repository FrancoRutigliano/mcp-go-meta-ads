package meta

import (
	"net/http"
	"net/url"
)

// formOf devuelve los parámetros de la llamada, vengan en la URL (GET) o en
// el cuerpo (POST).
func formOf(r *http.Request) url.Values {
	if err := r.ParseForm(); err != nil {
		return url.Values{}
	}
	return r.Form
}
