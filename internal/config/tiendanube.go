package config

import (
	"errors"
	"strconv"
	"strings"
)

// ErrTiendanubeIncomplete: hay una sola de las dos credenciales de Tiendanube, o
// el id de la tienda no es un número. Medio configurado es peor que apagado.
var ErrTiendanubeIncomplete = errors.New("config: TIENDANUBE_ACCESS_TOKEN y TIENDANUBE_STORE_ID (numérico) van juntos")

// TiendanubeConfig es la conexión de sólo lectura con la tienda.
type TiendanubeConfig struct {
	AccessToken string // secreto — no debe loguearse jamás
	StoreID     string
	UserAgent   string // vacío = el del adaptador
}

// Enabled indica si la tienda está conectada.
func (t TiendanubeConfig) Enabled() bool { return t.AccessToken != "" }

func loadTiendanube(getenv func(string) string) (TiendanubeConfig, error) {
	t := TiendanubeConfig{
		AccessToken: strings.TrimSpace(getenv("TIENDANUBE_ACCESS_TOKEN")),
		StoreID:     strings.TrimSpace(getenv("TIENDANUBE_STORE_ID")),
		UserAgent:   strings.TrimSpace(getenv("TIENDANUBE_USER_AGENT")),
	}
	if t.AccessToken == "" && t.StoreID == "" {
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
	return t.StoreID
}
