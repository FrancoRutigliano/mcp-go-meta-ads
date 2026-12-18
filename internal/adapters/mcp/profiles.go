package mcp

import (
	"github.com/mark3labs/mcp-go/server"
)

// Profile es un recorte de las tools para un endpoint (DECISIONES.md #57):
// así el modelo ve sólo lo que usa en cada canal y no casi 50 tools.
type Profile string

const (
	// ProfileAds son los anuncios de Meta: todo menos lo que es sólo de la tienda.
	ProfileAds Profile = "anuncios"
	// ProfileStore son los mails y la tienda: Tiendanube y la recuperación de carritos.
	ProfileStore Profile = "tienda"
)

// storeOnly son las tools que no van en anuncios.
var storeOnly = map[string]bool{
	"tn_get_abandoned_checkouts":      true,
	"propose_checkout_recovery_email": true,
	"get_recovery_batch_link":         true,
	"get_email_results":               true,
	"get_mail_learnings":              true,
	"upsert_mail_learning":            true,
	"propose_post_purchase_mail":      true,
	"get_post_purchase_mail":          true,
	"get_post_purchase_stop_link":     true,
	"propose_mail_campaign":           true,
	"get_mail_campaigns":              true,
	"get_campaign_stop_link":          true,
	"send_test_mail":                  true,
	"tn_get_customers":                true,
	"get_mail_quota":                  true,
}

// shared son las tools de la tienda que anuncios también usa: el stock y las
// ventas reales con las que se decide.
var shared = map[string]bool{
	"tn_get_orders":        true,
	"tn_get_product":       true,
	"tn_get_product_costs": true,
	"tn_get_products":      true,
	"tn_get_sales_summary": true,
}

// Includes dice si la tool va en este endpoint. Una tool nueva va en anuncios
// salvo que se la anote acá.
func (p Profile) Includes(tool string) bool {
	switch p {
	case ProfileAds:
		return !storeOnly[tool]
	case ProfileStore:
		return storeOnly[tool] || shared[tool]
	default:
		return false
	}
}

// ProfileServer arma un servidor MCP con las tools de full que van en p. Los
// handlers son los mismos: las dos puertas dan a los mismos frenos.
func ProfileServer(full *server.MCPServer, name, version string, p Profile) *server.MCPServer {
	s := server.NewMCPServer(name+"-"+string(p), version,
		server.WithToolCapabilities(true),
		server.WithRecovery(),
	)
	var tools []server.ServerTool
	for toolName, t := range full.ListTools() {
		if p.Includes(toolName) {
			tools = append(tools, *t)
		}
	}
	s.AddTools(tools...)
	return s
}
