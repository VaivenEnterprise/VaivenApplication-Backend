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

// MinMFAKeyLen es la longitud mínima de MFA_ENCRYPTION_KEY (spec 019, RF-02).
const MinMFAKeyLen = 32

// ErrMFACipher indica un texto cifrado ilegible o con otra llave. No distingue
// el motivo a propósito y nunca incluye el valor.
var ErrMFACipher = errors.New("security: secreto de MFA ilegible")

// mfaCipherVersion encabeza todo texto cifrado: «v1:<id de llave>:<base64>».
const mfaCipherVersion = "v1"

type mfaKey struct {
	id   string
	aead cipher.AEAD
}

// MFACipher cifra los secretos TOTP en reposo con AES-256-GCM (spec 019, RF-02).
// La llave de aplicación sale de MFA_ENCRYPTION_KEY (distinta de la del JWT);
// se deriva con SHA-256 y un contexto fijo. Para rotar la llave se pone la
// nueva en MFA_ENCRYPTION_KEY y la anterior en MFA_ENCRYPTION_KEY_PREVIOUS:
// se descifra con cualquiera de las dos (por el id de llave del texto) y se
// cifra siempre con la nueva.
type MFACipher struct {
	current mfaKey
	old     *mfaKey
}

func newMFAKey(raw string) (mfaKey, error) {
	if len(raw) < MinMFAKeyLen {
		return mfaKey{}, fmt.Errorf("security: la llave de MFA debe tener al menos %d bytes", MinMFAKeyLen)
	}
	sum := sha256.Sum256([]byte("vaiven-mfa-aes256-gcm|" + raw))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return mfaKey{}, fmt.Errorf("security: llave de MFA: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return mfaKey{}, fmt.Errorf("security: llave de MFA: %w", err)
	}
	id := sha256.Sum256([]byte("vaiven-mfa-key-id|" + raw))
	return mfaKey{id: hex.EncodeToString(id[:4]), aead: aead}, nil
}

// NewMFACipher crea el cifrador. previous puede ir vacío.
func NewMFACipher(current, previous string) (*MFACipher, error) {
	cur, err := newMFAKey(current)
	if err != nil {
		return nil, err
	}
	c := &MFACipher{current: cur}
	if previous != "" {
		old, err := newMFAKey(previous)
		if err != nil {
			return nil, fmt.Errorf("security: llave anterior: %w", err)
		}
		if old.id == cur.id {
			return nil, errors.New("security: la llave anterior de MFA debe ser distinta de la actual")
		}
		c.old = &old
	}
	return c, nil
}

// Encrypt cifra plain ligado a aad (el id de la cuenta): un secreto copiado a
// otra cuenta no descifra.
func (c *MFACipher) Encrypt(plain []byte, aad string) (string, error) {
	nonce := make([]byte, c.current.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("security: nonce de MFA: %w", err)
	}
	sealed := c.current.aead.Seal(nonce, nonce, plain, []byte(aad))
	return mfaCipherVersion + ":" + c.current.id + ":" + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// Decrypt descifra un texto producido por Encrypt con la misma aad.
func (c *MFACipher) Decrypt(text, aad string) ([]byte, error) {
	parts := strings.Split(text, ":")
	if len(parts) != 3 || parts[0] != mfaCipherVersion {
		return nil, ErrMFACipher
	}
	key := &c.current
	if parts[1] != key.id {
		if c.old == nil || parts[1] != c.old.id {
			return nil, ErrMFACipher
		}
		key = c.old
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(raw) <= key.aead.NonceSize() {
		return nil, ErrMFACipher
	}
	n := key.aead.NonceSize()
	plain, err := key.aead.Open(nil, raw[:n], raw[n:], []byte(aad))
	if err != nil {
		return nil, ErrMFACipher
	}
	return plain, nil
}
