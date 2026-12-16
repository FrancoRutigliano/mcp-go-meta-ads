package main

import (
	"fmt"
	"net/http"

	"github.com/mark3labs/mcp-go/server"

	mcpadapter "github.com/mashats/meta-ads-manager/internal/adapters/mcp"
	"github.com/mashats/meta-ads-manager/internal/adapters/oauth"
	"github.com/mashats/meta-ads-manager/internal/config"
)

// profileEndpoints son los endpoints recortados (DECISIONES.md #57). /mcp
// sigue con todas las tools para que el conector de hoy no se rompa.
var profileEndpoints = []struct {
	path    string
	profile mcpadapter.Profile
}{
	{"/mcp/anuncios", mcpadapter.ProfileAds},
	{"/mcp/tienda", mcpadapter.ProfileStore},
}

// buildProfileEndpoints arma un servidor MCP por recorte, con su propio login:
// el bearer fijo sirve en todos, y un token OAuth sólo en el endpoint para el
// que se emitió.
func buildProfileEndpoints(full *server.MCPServer, cfg config.OAuthConfig, verifier *oauth.Verifier, base mcpadapter.AuthConfig) ([]mcpadapter.EndpointConfig, error) {
	out := make([]mcpadapter.EndpointConfig, 0, len(profileEndpoints))
	for _, e := range profileEndpoints {
		srv := mcpadapter.ProfileServer(full, serverName, serverVersion, e.profile)
		auth := base
		auth.Verifier = nil
		oauthCfg := cfg.ForEndpoint(e.path)
		auth.ResourceMetadataURL = oauthCfg.MetadataURL()
		if verifier != nil {
			v, err := verifier.ForResource(oauthCfg.Resource)
			if err != nil {
				return nil, fmt.Errorf("endpoint %s: %w", e.path, err)
			}
			auth.Verifier = v
		}
		meta := metadataConfig(oauthCfg)
		if meta != nil {
			meta.ResourceName = serverName + " (" + string(e.profile) + ")"
		}
		out = append(out, mcpadapter.EndpointConfig{
			Path:     e.path,
			Handler:  http.Handler(server.NewStreamableHTTPServer(srv, server.WithEndpointPath(e.path))),
			Auth:     auth,
			Metadata: meta,
		})
	}
	return out, nil
}
