package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/security"
)

// runJWTKeygen es `admin jwt-keygen --out ARCHIVO [--kid KID]` (spec 024, fase
// 4): genera un par ES256 (P-256) y un kid. Escribe la clave PRIVADA solo en
// ARCHIVO (modo 600, sin sobrescribir) con el formato de un .env
// (JWT_SIGNING_KEY=<base64 del PEM>, JWT_SIGNING_KID=<kid>), listo para
// kv-import.sh; por stdout imprime SOLO la parte pública y el kid. No lee la
// configuración ni toca ningún servicio. Sale con 0 o 2.
func runJWTKeygen(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("jwt-keygen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "", "archivo donde se escribe la clave privada (modo 600, no debe existir)")
	kid := fs.String("kid", "", "identificador de clave (por omisión, derivado de la pública)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *out == "" || fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, "uso: admin jwt-keygen --out ARCHIVO [--kid KID]")
		return 2
	}
	if *kid != "" && !security.ValidKID(*kid) {
		_, _ = fmt.Fprintln(stderr, "error: kid inválido (1 a 64 caracteres A-Z a-z 0-9 . _ -)")
		return 2
	}
	k, err := security.GenerateES256Key()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if *kid != "" {
		k.KID = *kid
	}
	content := "JWT_SIGNING_KEY=" + security.EncodeOneLine(k.PrivatePEM) + "\nJWT_SIGNING_KID=" + k.KID + "\n"
	if err := writePrivateFile(*out, content); err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	_, _ = fmt.Fprintf(stdout, "kid: %s\n", k.KID)
	_, _ = fmt.Fprintf(stdout, "JWT_VERIFY_KEYS (elemento para cuando esta clave pase a ser la anterior):\n%s\n\n", security.FormatVerifyKey(k.KID, k.PublicPEM))
	_, _ = fmt.Fprintf(stdout, "clave pública:\n%s", k.PublicPEM)
	_, _ = fmt.Fprintf(stdout, "\nclave privada escrita en %s (modo 600); no se imprimió.\n", *out)
	return 0
}

// writePrivateFile crea path con modo 600 y falla si ya existe.
func writePrivateFile(path, content string) (err error) {
	// La ruta la elige quien opera la herramienta; O_EXCL impide pisar archivos.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: ruta de la persona operadora
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s ya existe: no se sobrescribe", path)
		}
		return fmt.Errorf("no se pudo crear %s: %w", path, err)
	}
	defer func() {
		if cerr := f.Close(); err == nil && cerr != nil {
			err = cerr
		}
	}()
	if _, err := f.WriteString(content); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("no se pudo escribir %s: %w", path, err)
	}
	return nil
}
