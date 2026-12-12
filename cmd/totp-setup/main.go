// Comando totp-setup: genera la clave del código de 6 dígitos con el que Franco
// aprueba recomendaciones y topes de gasto (DECISIONES.md #24).
//
//	go run ./cmd/totp-setup
//
// Muestra un QR para escanear con una app de autenticación (Google
// Authenticator, 1Password, Authy...) y la clave para cargar en Railway como
// APPROVAL_TOTP_SECRET. Después pide un código para comprobar que quedó bien.
// La clave no se guarda en ningún archivo.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mdp/qrterminal/v3"
	"github.com/pquerna/otp"
	pqtotp "github.com/pquerna/otp/totp"
)

const (
	issuer      = "Mas Hats Ads"
	accountName = "aprobaciones"
	maxTries    = 3
)

func main() {
	key, err := pqtotp.Generate(pqtotp.GenerateOpts{Issuer: issuer, AccountName: accountName, SecretSize: 20})
	if err != nil {
		fmt.Fprintln(os.Stderr, "no se pudo generar la clave:", err)
		os.Exit(1)
	}
	qrterminal.GenerateHalfBlock(key.URL(), qrterminal.L, os.Stdout)
	if err := run(os.Stdin, os.Stdout, key); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run muestra la clave y pide códigos hasta que uno sea válido.
func run(in io.Reader, out io.Writer, key *otp.Key) error {
	fmt.Fprintf(out, "\n1. Escaneá el QR con tu app de autenticación (o cargá la clave a mano).\n")
	fmt.Fprintf(out, "2. En Railway, variable APPROVAL_TOTP_SECRET = %s\n", key.Secret())
	fmt.Fprintf(out, "   No la pegues en el chat ni en ningún archivo del repositorio.\n\n")
	scanner := bufio.NewScanner(in)
	for range maxTries {
		fmt.Fprint(out, "3. Escribí el código de 6 dígitos que muestra la app: ")
		if !scanner.Scan() {
			return fmt.Errorf("no se recibió ningún código")
		}
		if pqtotp.Validate(strings.TrimSpace(scanner.Text()), key.Secret()) {
			fmt.Fprintln(out, "Listo: el código coincide. Ya podés cargar la clave en Railway.")
			return nil
		}
		fmt.Fprintln(out, "Ese código no coincide; esperá el próximo y probá de nuevo.")
	}
	return fmt.Errorf("ningún código coincidió: volvé a correr el comando y escaneá el QR nuevo")
}
