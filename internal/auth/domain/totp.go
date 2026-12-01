package domain

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 exige HMAC-SHA1 por compatibilidad con las apps autenticadoras.
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Parámetros del TOTP (RFC 6238, spec 019): SHA-1, 6 dígitos, 30 s y ventana
// de ±1 paso. Son los valores por omisión de las apps autenticadoras.
const (
	TOTPDigits    = 6
	TOTPPeriod    = 30 * time.Second
	TOTPWindow    = 1
	TOTPSecretLen = 20 // 160 bits, el tamaño de la salida de SHA-1
	// TOTPIssuer es el nombre que muestra la app autenticadora.
	TOTPIssuer = "VAIVEN"
)

// secretEncoding es base32 sin relleno, el formato de las URI otpauth.
var secretEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateTOTPSecret devuelve un secreto aleatorio de 160 bits.
func GenerateTOTPSecret() ([]byte, error) {
	b := make([]byte, TOTPSecretLen)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("totp: generar secreto: %w", err)
	}
	return b, nil
}

// TOTPStep es el contador de 30 s que corresponde al instante t.
func TOTPStep(t time.Time) int64 {
	return t.Unix() / int64(TOTPPeriod/time.Second)
}

// hotp es HOTP (RFC 4226) con truncamiento dinámico.
func hotp(secret []byte, counter uint64, digits int) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, secret) //nolint:gosec // ver arriba.
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	bin := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	mod := uint32(1)
	for i := 0; i < digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, bin%mod)
}

// TOTPCode calcula el código del paso dado.
func TOTPCode(secret []byte, step int64) string {
	if step < 0 {
		step = 0
	}
	return hotp(secret, uint64(step), TOTPDigits)
}

// MatchTOTP comprueba code contra los pasos now-1, now y now+1 y devuelve el
// paso que coincide. La comparación es de tiempo constante y recorre siempre
// toda la ventana.
func MatchTOTP(secret []byte, code string, now time.Time) (int64, bool) {
	if !IsTOTPCode(code) {
		return 0, false
	}
	cur := TOTPStep(now)
	matched, ok := int64(0), false
	for d := int64(-TOTPWindow); d <= TOTPWindow; d++ {
		step := cur + d
		if step < 0 {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(TOTPCode(secret, step)), []byte(code)) == 1 {
			matched, ok = step, true
		}
	}
	return matched, ok
}

// IsTOTPCode indica si s tiene la forma de un código TOTP (6 dígitos).
func IsTOTPCode(s string) bool {
	if len(s) != TOTPDigits {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// EncodeTOTPSecret devuelve el secreto en base32 sin relleno.
func EncodeTOTPSecret(secret []byte) string { return secretEncoding.EncodeToString(secret) }

// TOTPURI arma la URI otpauth:// que la app muestra como código QR. Lleva el
// secreto: solo se entrega una vez, al enrolar (RF-01).
func TOTPURI(accountEmail string, secret []byte) string {
	label := url.PathEscape(TOTPIssuer + ":" + accountEmail)
	q := url.Values{}
	q.Set("secret", EncodeTOTPSecret(secret))
	q.Set("issuer", TOTPIssuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprint(TOTPDigits))
	q.Set("period", fmt.Sprint(int(TOTPPeriod/time.Second)))
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// Códigos de recuperación (RF-04): 10 códigos de 16 caracteres base32 (80 bits)
// con el formato XXXX-XXXX-XXXX-XXXX. Con tanta entropía basta un SHA-256 para
// guardarlos (un argon2id por intento sobre 10 candidatos no aporta nada y
// gasta el turno de contraseñas).
const (
	RecoveryCodeCount = 10
	recoveryCodeBytes = 10 // 80 bits = 16 caracteres base32
)

// GenerateRecoveryCodes devuelve RecoveryCodeCount códigos nuevos.
func GenerateRecoveryCodes() ([]string, error) {
	out := make([]string, 0, RecoveryCodeCount)
	for len(out) < RecoveryCodeCount {
		b := make([]byte, recoveryCodeBytes)
		if _, err := rand.Read(b); err != nil {
			return nil, fmt.Errorf("totp: generar códigos de recuperación: %w", err)
		}
		raw := secretEncoding.EncodeToString(b)
		out = append(out, raw[0:4]+"-"+raw[4:8]+"-"+raw[8:12]+"-"+raw[12:16])
	}
	return out, nil
}

// NormalizeRecoveryCode quita separadores y pasa a mayúsculas.
func NormalizeRecoveryCode(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	return strings.NewReplacer("-", "", " ", "").Replace(code)
}

// IsRecoveryCode indica si code, normalizado, tiene la forma de un código de
// recuperación (16 caracteres base32).
func IsRecoveryCode(code string) bool {
	n := NormalizeRecoveryCode(code)
	if len(n) != 16 {
		return false
	}
	for i := 0; i < len(n); i++ {
		c := n[i]
		if (c < 'A' || c > 'Z') && (c < '2' || c > '7') {
			return false
		}
	}
	return true
}

// HashRecoveryCode es lo único que se guarda del código (SHA-256 en hex).
func HashRecoveryCode(code string) string {
	sum := sha256.Sum256([]byte(NormalizeRecoveryCode(code)))
	return fmt.Sprintf("%x", sum)
}
