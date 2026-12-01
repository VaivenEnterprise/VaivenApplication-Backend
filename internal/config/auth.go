package config

import (
	"strconv"
	"time"
)

// minJWTSecretLen es la longitud mínima de JWT_ACCESS_SECRET (spec 003, P-02).
const minJWTSecretLen = 32

// minMFAKeyLen es la longitud mínima de MFA_ENCRYPTION_KEY (spec 019, RF-02).
const minMFAKeyLen = 32

// minPIIKeyLen es la longitud mínima de PII_ENCRYPTION_KEY (spec 024, T031).
const minPIIKeyLen = 32

// Auth es la configuración de la autenticación (spec 003, plan §5).
type Auth struct {
	// AccessSecret firma los tokens de acceso (HS256). Obligatorio salvo en test.
	AccessSecret Secret
	// AccessTTL es la vida del token de acceso (15 min por defecto).
	AccessTTL time.Duration
	// RefreshTTL es la vida del refresh token (30 días por defecto).
	RefreshTTL time.Duration
	// RateLimitPerMin es el límite por IP de register, login y refresh (RF-07).
	RateLimitPerMin int
	// LoginAttemptsPerAccount son los intentos de login por cuenta cada
	// 15 min (20 por defecto); complementa el límite por IP.
	LoginAttemptsPerAccount int

	// Segundo factor TOTP (spec 019).
	// MFAEncryptionKey cifra los secretos TOTP en reposo (AES-GCM). Distinta de
	// JWT_ACCESS_SECRET. Obligatoria en staging y production, y siempre que
	// MFARequiredForAdmin esté encendida; en development y test es opcional
	// (sin ella las rutas /me/mfa responden 503).
	MFAEncryptionKey Secret
	// MFAEncryptionKeyPrevious es la llave anterior durante una rotación: solo
	// descifra.
	MFAEncryptionKeyPrevious Secret
	// MFARequiredForAdmin exige el segundo factor en toda ruta /admin/*.
	// Encendida por omisión en staging y production.
	MFARequiredForAdmin bool
	// MFAAttemptsPerAccount son los intentos de código por cuenta cada 15 min.
	MFAAttemptsPerAccount int

	// Cifrado por campo de datos personales (spec 024, T031).
	// PIIEncryptionEnabled activa el cifrado de escritura del teléfono. Con
	// ella en false la API sigue leyendo lo ya cifrado (si hay llave) y escribe
	// en claro, para poder desplegar el código antes de crear la llave.
	PIIEncryptionEnabled bool
	// PIIEncryptionKey cifra los datos personales en reposo (AES-256-GCM).
	// Distinta de JWT_ACCESS_SECRET y de MFA_ENCRYPTION_KEY. Obligatoria con
	// PIIEncryptionEnabled en true.
	PIIEncryptionKey Secret
	// PIIEncryptionKeyPrevious es la llave anterior durante una rotación: solo
	// descifra.
	PIIEncryptionKeyPrevious Secret
}

// MFAEnabled indica si el segundo factor está disponible en este entorno.
func (a Auth) MFAEnabled() bool { return a.MFAEncryptionKey != "" }

// loadAuth exige JWT_ACCESS_SECRET (≥ 32 caracteres) en todos los entornos
// salvo test. El valor nunca aparece en los mensajes de error.
func loadAuth(r *reader, appEnv string) Auth {
	a := Auth{
		AccessTTL:               r.duration("JWT_ACCESS_TTL", 15*time.Minute),
		RefreshTTL:              r.duration("REFRESH_TTL", 720*time.Hour),
		RateLimitPerMin:         r.positiveInt("RATE_LIMIT_AUTH_PER_MIN", 10),
		LoginAttemptsPerAccount: r.positiveInt("LOGIN_ATTEMPTS_PER_ACCOUNT", 20),
	}
	var secret string
	if appEnv == EnvTest {
		secret = r.text("JWT_ACCESS_SECRET", "")
	} else {
		secret = r.required("JWT_ACCESS_SECRET")
	}
	if secret != "" && len(secret) < minJWTSecretLen {
		r.fail("JWT_ACCESS_SECRET", "debe tener al menos 32 caracteres")
	}
	a.AccessSecret = Secret(secret)
	loadMFA(r, appEnv, &a)
	loadPII(r, &a)
	return a
}

// loadMFA lee la configuración del segundo factor (spec 019). La llave de
// cifrado nunca aparece en los mensajes de error.
func loadMFA(r *reader, appEnv string, a *Auth) {
	a.MFARequiredForAdmin = r.boolean("MFA_REQUIRED_FOR_ADMIN", isDeployed(appEnv))
	a.MFAAttemptsPerAccount = r.positiveInt("MFA_ATTEMPTS_PER_ACCOUNT", 10)
	key := r.text("MFA_ENCRYPTION_KEY", "")
	prev := r.text("MFA_ENCRYPTION_KEY_PREVIOUS", "")
	a.MFAEncryptionKey, a.MFAEncryptionKeyPrevious = Secret(key), Secret(prev)
	switch {
	case key == "" && (isDeployed(appEnv) || a.MFARequiredForAdmin):
		r.fail("MFA_ENCRYPTION_KEY", "obligatoria (en staging y production, y con MFA_REQUIRED_FOR_ADMIN=true)")
	case key != "" && len(key) < minMFAKeyLen:
		r.fail("MFA_ENCRYPTION_KEY", "debe tener al menos 32 bytes")
	case key != "" && key == a.AccessSecret.Reveal():
		r.fail("MFA_ENCRYPTION_KEY", "debe ser distinta de JWT_ACCESS_SECRET")
	}
	if prev != "" {
		switch {
		case key == "":
			r.fail("MFA_ENCRYPTION_KEY_PREVIOUS", "requiere MFA_ENCRYPTION_KEY")
		case len(prev) < minMFAKeyLen:
			r.fail("MFA_ENCRYPTION_KEY_PREVIOUS", "debe tener al menos 32 bytes")
		case prev == key:
			r.fail("MFA_ENCRYPTION_KEY_PREVIOUS", "debe ser distinta de MFA_ENCRYPTION_KEY")
		}
	}
}

// loadPII lee la configuración del cifrado por campo (spec 024, T031). Las
// llaves nunca aparecen en los mensajes de error.
func loadPII(r *reader, a *Auth) {
	a.PIIEncryptionEnabled = r.boolean("PII_ENCRYPTION_ENABLED", false)
	key := r.text("PII_ENCRYPTION_KEY", "")
	prev := r.text("PII_ENCRYPTION_KEY_PREVIOUS", "")
	a.PIIEncryptionKey, a.PIIEncryptionKeyPrevious = Secret(key), Secret(prev)
	switch {
	case key == "" && a.PIIEncryptionEnabled:
		r.fail("PII_ENCRYPTION_KEY", "obligatoria con PII_ENCRYPTION_ENABLED=true")
	case key != "" && len(key) < minPIIKeyLen:
		r.fail("PII_ENCRYPTION_KEY", "debe tener al menos 32 bytes")
	case key != "" && key == a.AccessSecret.Reveal():
		r.fail("PII_ENCRYPTION_KEY", "debe ser distinta de JWT_ACCESS_SECRET")
	case key != "" && key == a.MFAEncryptionKey.Reveal():
		r.fail("PII_ENCRYPTION_KEY", "debe ser distinta de MFA_ENCRYPTION_KEY")
	}
	if prev != "" {
		switch {
		case key == "":
			r.fail("PII_ENCRYPTION_KEY_PREVIOUS", "requiere PII_ENCRYPTION_KEY")
		case len(prev) < minPIIKeyLen:
			r.fail("PII_ENCRYPTION_KEY_PREVIOUS", "debe tener al menos 32 bytes")
		case prev == key:
			r.fail("PII_ENCRYPTION_KEY_PREVIOUS", "debe ser distinta de PII_ENCRYPTION_KEY")
		}
	}
}

// positiveInt lee un entero mayor que cero.
func (r *reader) positiveInt(key string, def int) int {
	v, ok := r.value(key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		r.fail(key, "debe ser un entero mayor que cero")
		return def
	}
	return n
}
