package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// MinPIIKeyLen es la longitud mínima de PII_ENCRYPTION_KEY (spec 024, T031).
const MinPIIKeyLen = 32

// ErrPIICipher indica un texto cifrado ilegible, manipulado o de otra
// cuenta/llave. No distingue el motivo y nunca incluye el valor.
var ErrPIICipher = errors.New("security: dato personal ilegible")

// piiCipherVersion encabeza todo texto cifrado: «v1:<id de llave>:<base64>».
const piiCipherVersion = "v1"

// IsPIICiphertext indica si text tiene la forma de un valor cifrado por
// PIICipher (prefijo de versión). Un valor sin prefijo es texto en claro
// heredado.
func IsPIICiphertext(text string) bool {
	return strings.HasPrefix(text, piiCipherVersion+":")
}

type piiKey struct {
	id   string
	aead cipher.AEAD
}

// PIICipher cifra datos personales en reposo con AES-256-GCM (spec 024, T031),
// con el mismo esquema que MFACipher pero con llave y contexto propios: la
// llave sale de PII_ENCRYPTION_KEY (distinta de JWT y MFA) y se deriva con
// SHA-256 y un contexto fijo. Para rotar se pone la nueva en
// PII_ENCRYPTION_KEY y la anterior en PII_ENCRYPTION_KEY_PREVIOUS: se descifra
// con cualquiera (por el id de llave) y se cifra siempre con la nueva.
type PIICipher struct {
	current piiKey
	old     *piiKey
}

func newPIIKey(raw string) (piiKey, error) {
	if len(raw) < MinPIIKeyLen {
		return piiKey{}, fmt.Errorf("security: la llave de datos personales debe tener al menos %d bytes", MinPIIKeyLen)
	}
	sum := sha256.Sum256([]byte("vaiven-pii-aes256-gcm|" + raw))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return piiKey{}, fmt.Errorf("security: llave de datos personales: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return piiKey{}, fmt.Errorf("security: llave de datos personales: %w", err)
	}
	id := sha256.Sum256([]byte("vaiven-pii-key-id|" + raw))
	return piiKey{id: hex.EncodeToString(id[:4]), aead: aead}, nil
}

// NewPIICipher crea el cifrador. previous puede ir vacío.
func NewPIICipher(current, previous string) (*PIICipher, error) {
	cur, err := newPIIKey(current)
	if err != nil {
		return nil, err
	}
	c := &PIICipher{current: cur}
	if previous != "" {
		old, err := newPIIKey(previous)
		if err != nil {
			return nil, fmt.Errorf("security: llave anterior: %w", err)
		}
		if old.id == cur.id {
			return nil, errors.New("security: la llave anterior de datos personales debe ser distinta de la actual")
		}
		c.old = &old
	}
	return c, nil
}

// Encrypt cifra plain ligado a aad (id de la cuenta + nombre del campo): un
// valor copiado a otra cuenta o a otro campo no descifra.
func (c *PIICipher) Encrypt(plain []byte, aad string) (string, error) {
	nonce := make([]byte, c.current.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("security: nonce de datos personales: %w", err)
	}
	sealed := c.current.aead.Seal(nonce, nonce, plain, []byte(aad))
	return piiCipherVersion + ":" + c.current.id + ":" + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// Decrypt descifra un texto producido por Encrypt con la misma aad. Cualquier
// fallo (formato, llave desconocida, valor alterado) devuelve ErrPIICipher.
func (c *PIICipher) Decrypt(text, aad string) ([]byte, error) {
	parts := strings.Split(text, ":")
	if len(parts) != 3 || parts[0] != piiCipherVersion {
		return nil, ErrPIICipher
	}
	key := &c.current
	if parts[1] != key.id {
		if c.old == nil || parts[1] != c.old.id {
			return nil, ErrPIICipher
		}
		key = c.old
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(raw) <= key.aead.NonceSize() {
		return nil, ErrPIICipher
	}
	n := key.aead.NonceSize()
	plain, err := key.aead.Open(nil, raw[:n], raw[n:], []byte(aad))
	if err != nil {
		return nil, ErrPIICipher
	}
	return plain, nil
}

// IsCurrent indica si text está cifrado con la llave actual (no con la
// anterior ni en claro). Sirve para decidir si hay que re-cifrar.
func (c *PIICipher) IsCurrent(text string) bool {
	return strings.HasPrefix(text, piiCipherVersion+":"+c.current.id+":")
}
