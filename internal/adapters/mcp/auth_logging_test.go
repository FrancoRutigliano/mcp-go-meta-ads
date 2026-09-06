package mcp

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/adapters/oauth"
)

// captureLogs devuelve un logger que escribe a un buffer inspeccionable.
func captureLogs() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})), &buf
}

func TestAuth_LogsRejectionReason(t *testing.T) {
	// Arrange: sin esto, un conector que falla es invisible desde los logs y el
	// operador no tiene forma de saber por qué se rechaza.
	logger, buf := captureLogs()
	h := oauthMiddleware(t, AuthConfig{
		Verifier: fakeVerifier{accept: "otro", err: oauth.ErrInvalidToken},
		Logger:   logger,
	})

	// Act
	do(h, "Bearer token-cualquiera")

	// Assert
	out := buf.String()
	if out == "" {
		t.Fatal("un rechazo debe dejar rastro en el log")
	}
	if !strings.Contains(out, "token inválido") {
		t.Errorf("el log debe explicar el motivo, got %s", out)
	}
}

func TestAuth_LogsNeverContainTheToken(t *testing.T) {
	// El motivo del rechazo es útil; el token es una credencial. Nunca juntos.
	const secreto = "token-secreto-que-no-debe-loguearse"
	logger, buf := captureLogs()
	h := oauthMiddleware(t, AuthConfig{Logger: logger})

	do(h, "Bearer "+secreto)

	if strings.Contains(buf.String(), secreto) {
		t.Error("el log filtró el token presentado")
	}
}

func TestAuth_LogsDistinguishMissingFromInvalid(t *testing.T) {
	// "no mandó nada" y "mandó algo que no sirve" son diagnósticos distintos:
	// el primero es el handshake normal de descubrimiento, el segundo es un
	// problema real de configuración.
	tests := []struct {
		name   string
		header string
		want   string
	}{
		{name: "sin credenciales", header: "", want: "sin credenciales"},
		{name: "token inválido", header: "Bearer basura", want: "token inválido"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger, buf := captureLogs()
			h := oauthMiddleware(t, AuthConfig{Logger: logger})

			do(h, tt.header)

			if !strings.Contains(buf.String(), tt.want) {
				t.Errorf("log = %s, quiero que contenga %q", buf.String(), tt.want)
			}
		})
	}
}

func TestAuth_LogsIncludeRequestPath(t *testing.T) {
	logger, buf := captureLogs()
	h := oauthMiddleware(t, AuthConfig{Logger: logger})

	do(h, "")

	if !strings.Contains(buf.String(), "/mcp") {
		t.Errorf("el log debe decir qué ruta se rechazó, got %s", buf.String())
	}
}

func TestAuth_SuccessIsNotLogged(t *testing.T) {
	// Un request válido por cada mensaje del cliente: loguearlos ahogaría la
	// señal que sí importa.
	logger, buf := captureLogs()
	h := oauthMiddleware(t, AuthConfig{Logger: logger})

	do(h, "Bearer "+testValidToken)

	if buf.String() != "" {
		t.Errorf("un request aceptado no debe loguear nada, got %s", buf.String())
	}
}
