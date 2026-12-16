package mcp

import (
	"net/http"

	"github.com/mark3labs/mcp-go/server"
)

// MetadataConfig describe el documento Protected Resource Metadata (RFC 9728)
// que este server publica.
//
// Es la pieza que convierte un 401 en algo accionable: el challenge apunta acá,
// y acá el cliente aprende a qué authorization server ir a pedir un token.
type MetadataConfig struct {
	// Path es la ruta donde se publica, derivada del resource identifier.
	Path string

	// Resource es la URI canónica de este endpoint MCP.
	Resource string

	// AuthorizationServers son los emisores que este server acepta.
	AuthorizationServers []string

	// ScopesSupported son los permisos que el cliente puede pedir.
	ScopesSupported []string

	// ResourceName es el nombre legible que ve la persona al autorizar.
	ResourceName string
}

// RouterConfig describe el árbol de rutas del servidor HTTP.
type RouterConfig struct {
	// Endpoint es la ruta del endpoint MCP (normalmente "/mcp").
	Endpoint string

	// MCPHandler es el transporte MCP propiamente dicho.
	MCPHandler http.Handler

	// Auth define cómo se protege el endpoint.
	Auth AuthConfig

	// Metadata publica el documento de descubrimiento. Nil lo omite: sin
	// OAuth configurado, anunciar un authorization server que no existe
	// mandaría al cliente a un callejón sin salida.
	Metadata *MetadataConfig

	// ApprovalPages es la página donde Franco aprueba con su código, servida
	// en ApprovalPaths sin el login del MCP: la protegen el link firmado y el
	// código. Nil la omite.
	ApprovalPages http.Handler
	ApprovalPaths []string

	// Extra son los endpoints recortados (anuncios, tienda).
	Extra []EndpointConfig

	// MailWebhook recibe los avisos de Resend en MailWebhookPath, sin el
	// login del MCP: lo protege la firma (DECISIONES.md #58). Nil lo omite.
	MailWebhookPath string
	MailWebhook     http.Handler

	// StorePrivacy hace que los webhooks de privacidad de Tiendanube borren
	// de verdad, con la firma comprobada (DECISIONES.md #61). Nil: no hay
	// copia de clientes y sólo se confirma la recepción (#31).
	StorePrivacy *StorePrivacy
}

// EndpointConfig es un endpoint MCP más del mismo servidor (DECISIONES.md
// #57), con su propio login y su propio documento de descubrimiento.
type EndpointConfig struct {
	Path     string
	Handler  http.Handler
	Auth     AuthConfig
	Metadata *MetadataConfig
}

// NewRouter compone el endpoint MCP, el documento de descubrimiento y el
// middleware de autenticación en un único handler.
//
// Vive acá y no en main() para que el armado —que es donde se decide qué queda
// protegido y qué queda público— sea verificable con tests.
func NewRouter(cfg RouterConfig) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(cfg.Endpoint, cfg.MCPHandler)
	if cfg.Metadata != nil {
		mux.Handle(cfg.Metadata.Path, metadataHandler(*cfg.Metadata))
	}

	// Los webhooks de privacidad de Tiendanube quedan fuera de la autenticación:
	// Tiendanube no manda nuestro bearer; los protege su firma.
	root := http.NewServeMux()
	root.Handle(webhookPrefix, tiendanubeWebhooks(cfg.StorePrivacy))
	// La política de privacidad y la eliminación de datos son públicas: Meta
	// las exige para publicar la app y no exponen nada de la cuenta.
	for path, page := range legalPages() {
		root.Handle(path, page)
	}
	if cfg.ApprovalPages != nil {
		for _, path := range cfg.ApprovalPaths {
			root.Handle(path, cfg.ApprovalPages)
		}
	}
	if cfg.MailWebhook != nil && cfg.MailWebhookPath != "" {
		root.Handle(cfg.MailWebhookPath, cfg.MailWebhook)
	}
	for _, e := range cfg.Extra {
		root.Handle(e.Path, NewAuthMiddleware(e.Auth)(e.Handler))
		if e.Metadata != nil {
			root.Handle(e.Metadata.Path, metadataHandler(*e.Metadata))
		}
	}
	root.Handle("/", NewAuthMiddleware(cfg.Auth)(mux))
	return root
}

// metadataHandler publica el documento RFC 9728 de un endpoint.
func metadataHandler(m MetadataConfig) http.Handler {
	return server.NewProtectedResourceMetadataHandler(server.ProtectedResourceMetadataConfig{
		Resource:               m.Resource,
		AuthorizationServers:   m.AuthorizationServers,
		ScopesSupported:        m.ScopesSupported,
		BearerMethodsSupported: []string{"header"},
		ResourceName:           m.ResourceName,
	})
}
