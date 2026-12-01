package security

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Algoritmos de firma de los tokens de acceso (spec 024, fase 4).
const (
	AlgHS256 = "HS256"
	AlgES256 = "ES256"
)

// kidPattern limita el identificador de clave a caracteres seguros para una
// cabecera JWT y para la lista JWT_VERIFY_KEYS.
var kidPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// ValidKID indica si kid es un identificador de clave aceptable.
func ValidKID(kid string) bool { return kidPattern.MatchString(kid) }

// VerifyKey es una clave PÚBLICA anterior que sigue aceptándose durante la
// ventana de rotación. PublicPEM es el PEM «PUBLIC KEY» (PKIX), en claro o en
// base64.
type VerifyKey struct {
	KID       string
	PublicPEM string
}

// KeyConfig describe cómo se firman y verifican los tokens de acceso.
//
//   - Alg HS256: se firma con HMACSecret (comportamiento histórico).
//   - Alg ES256: se firma con SigningKey (PKCS#8 EC P-256) y la cabecera kid;
//     se verifica con la pública de SigningKey y las de VerifyKeys.
//   - AcceptHS256: además acepta tokens HS256 firmados con HMACSecret; es solo
//     para la migración, para no cerrar sesiones. Retírese tras un TTL de acceso.
type KeyConfig struct {
	Alg         string
	HMACSecret  string
	SigningKey  string
	SigningKID  string
	VerifyKeys  []VerifyKey
	AcceptHS256 bool
}

// decodePEMValue acepta un PEM tal cual (con saltos de línea reales o
// escritos como «\n») o su base64 en una sola línea, que es la forma que cabe
// en un env_file y en Key Vault.
func decodePEMValue(v string) ([]byte, error) {
	v = strings.TrimSpace(strings.ReplaceAll(v, `\n`, "\n"))
	if v == "" {
		return nil, errors.New("vacío")
	}
	if strings.HasPrefix(v, "-----BEGIN") {
		return []byte(v), nil
	}
	raw, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return nil, errors.New("ni PEM ni base64")
	}
	return raw, nil
}

// ParseECPrivateKey lee una clave privada PKCS#8 EC P-256. Los errores nunca
// incluyen el material de la clave.
func ParseECPrivateKey(value string) (*ecdsa.PrivateKey, error) {
	raw, err := decodePEMValue(value)
	if err != nil {
		return nil, fmt.Errorf("security: clave de firma JWT inválida: %w", err)
	}
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, errors.New("security: la clave de firma JWT debe ser un PEM PKCS#8 «PRIVATE KEY»")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("security: la clave de firma JWT no es PKCS#8 válida")
	}
	ec, ok := k.(*ecdsa.PrivateKey)
	if !ok || ec.Curve != elliptic.P256() {
		return nil, errors.New("security: la clave de firma JWT debe ser EC P-256")
	}
	return ec, nil
}

// ParseECPublicKey lee una clave pública PKIX EC P-256.
func ParseECPublicKey(value string) (*ecdsa.PublicKey, error) {
	raw, err := decodePEMValue(value)
	if err != nil {
		return nil, fmt.Errorf("security: clave pública JWT inválida: %w", err)
	}
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "PUBLIC KEY" {
		return nil, errors.New("security: la clave pública JWT debe ser un PEM «PUBLIC KEY»")
	}
	k, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, errors.New("security: la clave pública JWT no es PKIX válida")
	}
	ec, ok := k.(*ecdsa.PublicKey)
	if !ok || ec.Curve != elliptic.P256() {
		return nil, errors.New("security: la clave pública JWT debe ser EC P-256")
	}
	return ec, nil
}

// GeneratedKey es un par de claves ES256 recién creado.
type GeneratedKey struct {
	KID        string
	PrivatePEM []byte // PKCS#8; nunca debe imprimirse
	PublicPEM  []byte // PKIX
}

// GenerateES256Key crea un par P-256 y un kid derivado de la pública (los
// primeros 8 bytes de su SHA-256, en hex).
func GenerateES256Key() (GeneratedKey, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return GeneratedKey{}, fmt.Errorf("security: generar clave: %w", err)
	}
	priv, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return GeneratedKey{}, fmt.Errorf("security: serializar clave privada: %w", err)
	}
	pub, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		return GeneratedKey{}, fmt.Errorf("security: serializar clave pública: %w", err)
	}
	sum := sha256.Sum256(pub)
	return GeneratedKey{
		KID:        hex.EncodeToString(sum[:8]),
		PrivatePEM: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: priv}),
		PublicPEM:  pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub}),
	}, nil
}

// EncodeOneLine devuelve el base64 de un PEM: la forma de una sola línea que
// admiten kv-import.sh y los env_file.
func EncodeOneLine(pemBytes []byte) string { return base64.StdEncoding.EncodeToString(pemBytes) }

// FormatVerifyKey da el formato de un elemento de JWT_VERIFY_KEYS: kid=base64(PEM público).
func FormatVerifyKey(kid string, publicPEM []byte) string {
	return kid + "=" + EncodeOneLine(publicPEM)
}

// ParseVerifyKeys lee JWT_VERIFY_KEYS: elementos «kid=base64(PEM público)»
// separados por comas.
func ParseVerifyKeys(list string) ([]VerifyKey, error) {
	var out []VerifyKey
	for _, item := range strings.Split(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		kid, val, ok := strings.Cut(item, "=")
		kid, val = strings.TrimSpace(kid), strings.TrimSpace(val)
		if !ok || !ValidKID(kid) || val == "" {
			return nil, errors.New("cada elemento debe ser kid=base64(PEM público) con un kid válido")
		}
		out = append(out, VerifyKey{KID: kid, PublicPEM: val})
	}
	return out, nil
}
