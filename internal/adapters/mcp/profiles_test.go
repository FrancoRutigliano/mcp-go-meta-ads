package mcp

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func TestProfileOf_AdsStoreAndShared(t *testing.T) {
	cases := map[string][]Profile{
		"get_campaigns":                   {ProfileAds},
		"confirm_action":                  {ProfileAds},
		"get_creative_frames":             {ProfileAds},
		"log_recommendation":              {ProfileAds},
		"tn_get_sales_summary":            {ProfileAds, ProfileStore},
		"tn_get_products":                 {ProfileAds, ProfileStore},
		"tn_get_abandoned_checkouts":      {ProfileStore},
		"propose_checkout_recovery_email": {ProfileStore},
		"get_recovery_batch_link":         {ProfileStore},
		"get_email_results":               {ProfileStore},
		"upsert_mail_learning":            {ProfileStore},
		"upsert_learning":                 {ProfileAds},
	}
	for tool, want := range cases {
		for _, p := range []Profile{ProfileAds, ProfileStore} {
			in := false
			for _, w := range want {
				in = in || w == p
			}
			if got := p.Includes(tool); got != in {
				t.Errorf("%s en %s = %v, quería %v", tool, p, got, in)
			}
		}
	}
}

func TestProfileServer_KeepsOnlyItsTools(t *testing.T) {
	full := server.NewMCPServer("full", "1", server.WithToolCapabilities(true))
	noop := func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcp.NewToolResultText("ok"), nil
	}
	for _, name := range []string{"get_campaigns", "tn_get_products", "propose_checkout_recovery_email"} {
		full.AddTool(mcp.NewTool(name), noop)
	}

	got := map[Profile][]string{}
	for _, p := range []Profile{ProfileAds, ProfileStore} {
		for name := range ProfileServer(full, "x", "1", p).ListTools() {
			got[p] = append(got[p], name)
		}
		sort.Strings(got[p])
	}

	if want := []string{"get_campaigns", "tn_get_products"}; !slices.Equal(got[ProfileAds], want) {
		t.Errorf("anuncios = %v, quería %v", got[ProfileAds], want)
	}
	if want := []string{"propose_checkout_recovery_email", "tn_get_products"}; !slices.Equal(got[ProfileStore], want) {
		t.Errorf("tienda = %v, quería %v", got[ProfileStore], want)
	}
	if len(full.ListTools()) != 3 {
		t.Error("el servidor completo no se toca")
	}
}

// Cada endpoint extra tiene su login y su documento de descubrimiento: un
// token emitido para un endpoint no abre otro.
func TestRouter_ExtraEndpointsHaveTheirOwnAuthAndMetadata(t *testing.T) {
	const adsPath, adsMeta = "/mcp/anuncios", "/.well-known/oauth-protected-resource/mcp/anuncios"
	h := NewRouter(RouterConfig{
		Endpoint:   testEndpoint,
		MCPHandler: okHandler(),
		Auth:       AuthConfig{Verifier: fakeVerifier{accept: testValidToken}},
		Extra: []EndpointConfig{{
			Path:    adsPath,
			Handler: okHandler(),
			Auth: AuthConfig{Verifier: fakeVerifier{accept: "token-anuncios"},
				ResourceMetadataURL: "https://mcp.example.com" + adsMeta},
			Metadata: &MetadataConfig{Path: adsMeta, Resource: "https://mcp.example.com" + adsPath,
				AuthorizationServers: []string{testIssuer}},
		}},
	})

	if got := get(h, http.MethodPost, adsPath, "token-anuncios").Code; got != http.StatusOK {
		t.Errorf("con su token: code = %d", got)
	}
	if got := get(h, http.MethodPost, adsPath, testValidToken).Code; got != http.StatusUnauthorized {
		t.Errorf("con el token de /mcp: code = %d", got)
	}
	rec := get(h, http.MethodPost, adsPath, "")
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Header().Get("WWW-Authenticate"), adsMeta) {
		t.Errorf("sin token: code = %d, challenge = %q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}
	if got := get(h, http.MethodGet, adsMeta, "").Code; got != http.StatusOK {
		t.Errorf("metadata: code = %d", got)
	}
	if got := get(h, http.MethodPost, testEndpoint, testValidToken).Code; got != http.StatusOK {
		t.Errorf("/mcp sigue igual: code = %d", got)
	}
}

// Un nombre mal escrito en las listas dejaría una tool de la tienda en
// anuncios sin que nadie lo note.
func TestProfileLists_NameRealTools(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var src strings.Builder
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src.Write(b)
	}
	// Toda tool de la tienda o de mails tiene que estar anotada: si no,
	// caería en anuncios y faltaría en tienda sin que nada falle.
	names := regexp.MustCompile(`(?:newTool|NewTool)\("([a-z_]+)"`).FindAllStringSubmatch(src.String(), -1)
	if len(names) < 40 {
		t.Fatalf("encontré %d tools en el código; el patrón dejó de servir", len(names))
	}
	for _, m := range names {
		name := m[1]
		looksStore := strings.HasPrefix(name, "tn_") || strings.Contains(name, "recovery") ||
			strings.Contains(name, "checkout") || strings.Contains(name, "mail")
		if looksStore && !storeOnly[name] && !shared[name] {
			t.Errorf("%s parece de la tienda y no está en storeOnly ni en shared", name)
		}
	}
	for _, list := range []map[string]bool{storeOnly, shared} {
		for name := range list {
			if !strings.Contains(src.String(), `newTool("`+name+`"`) && !strings.Contains(src.String(), `NewTool("`+name+`"`) {
				t.Errorf("%s no es una tool del servidor", name)
			}
		}
	}
}
