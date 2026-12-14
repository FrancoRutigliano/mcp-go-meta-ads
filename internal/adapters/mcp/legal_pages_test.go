package mcp

import (
	"net/http"
	"strings"
	"testing"
)

// Meta exige una política de privacidad y una URL de eliminación de datos
// públicas para publicar la app del MCP: tienen que verse sin el login del MCP.
func TestRouter_LegalPagesArePublic(t *testing.T) {
	h := NewRouter(RouterConfig{
		Endpoint:   testEndpoint,
		MCPHandler: okHandler(),
		Auth:       AuthConfig{Verifier: fakeVerifier{accept: testValidToken}},
	})

	cases := map[string]string{
		PathPrivacyPolicy: "Política de privacidad",
		PathDataDeletion:  "Eliminación de datos",
	}
	for path, title := range cases {
		rec := get(h, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: code = %d, tiene que verse sin token", path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("%s: Content-Type = %q", path, ct)
		}
		if !strings.Contains(rec.Body.String(), title) {
			t.Errorf("%s: falta el título %q", path, title)
		}
	}

	if got := get(h, http.MethodPost, PathPrivacyPolicy, "").Code; got != http.StatusMethodNotAllowed {
		t.Errorf("POST a la política: code = %d", got)
	}
	if got := get(h, http.MethodGet, PathPrivacyPolicy+"/otra", "").Code; got != http.StatusUnauthorized {
		t.Errorf("una ruta parecida no puede quedar abierta: code = %d", got)
	}
}
