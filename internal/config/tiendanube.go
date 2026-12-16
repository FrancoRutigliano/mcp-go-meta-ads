package config

import (
	"errors"
	"strconv"
	"strings"
)

// ErrTiendanubeIncomplete: hay una sola de las dos credenciales de Tiendanube, o
// el id de la tienda no es un número. Medio configurado es peor que apagado.
var ErrTiendanubeIncomplete = errors.New("config: TIENDANUBE_ACCESS_TOKEN y TIENDANUBE_STORE_ID (numérico) van juntos")

// ErrTiendanubeSecretAlone: TIENDANUBE_CLIENT_SECRET sin la conexión con la tienda.
var ErrTiendanubeSecretAlone = errors.New("config: TIENDANUBE_CLIENT_SECRET va con TIENDANUBE_ACCESS_TOKEN y TIENDANUBE_STORE_ID")

// TiendanubeConfig es la conexión de sólo lectura con la tienda.
type TiendanubeConfig struct {
	AccessToken string // secreto — no debe loguearse jamás
	StoreID     string
	UserAgent   string // vacío = el del adaptador
	// ClientSecret es la clave secreta de la app: firma los webhooks de
	// privacidad. Sin ella no hay copia de clientes (DECISIONES.md #61).
	ClientSecret string // secreto — no debe loguearse jamás
}

// Enabled indica si la tienda está conectada.
func (t TiendanubeConfig) Enabled() bool { return t.AccessToken != "" }

// CustomersEnabled indica si se puede guardar la copia de clientes: hace
// falta poder comprobar los pedidos de borrado de Tiendanube.
func (t TiendanubeConfig) CustomersEnabled() bool { return t.Enabled() && t.ClientSecret != "" }

func loadTiendanube(getenv func(string) string) (TiendanubeConfig, error) {
	t := TiendanubeConfig{
		AccessToken:  strings.TrimSpace(getenv("TIENDANUBE_ACCESS_TOKEN")),
		StoreID:      strings.TrimSpace(getenv("TIENDANUBE_STORE_ID")),
		UserAgent:    strings.TrimSpace(getenv("TIENDANUBE_USER_AGENT")),
		ClientSecret: strings.TrimSpace(getenv("TIENDANUBE_CLIENT_SECRET")),
	}
	if t.AccessToken == "" && t.StoreID == "" {
		if t.ClientSecret != "" {
			return TiendanubeConfig{}, ErrTiendanubeSecretAlone
		}
		return t, nil
	}
	if t.AccessToken == "" || t.StoreID == "" {
		return TiendanubeConfig{}, ErrTiendanubeIncomplete
	}
	if id, err := strconv.ParseInt(t.StoreID, 10, 64); err != nil || id <= 0 {
		return TiendanubeConfig{}, ErrTiendanubeIncomplete
	}
	return t, nil
}

func (t TiendanubeConfig) state() string {
	if !t.Enabled() {
		return "apagado"
	}
	if t.CustomersEnabled() {
		return t.StoreID + "+clientes"
	}
	return t.StoreID
}
