package config

import (
	"net"
	"net/mail"
	"net/url"
	"strings"
	"time"
)

// DefaultVerifyExistingBefore es el corte por defecto de la spec 026 (RF-10):
// las cuentas creadas antes se dan por verificadas.
var DefaultVerifyExistingBefore = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

// DefaultVerifiedAppURL abre la app en el inicio de sesión tras verificar el
// correo (spec 026, RF-07): esquema vaiven:// de app.config.ts.
const DefaultVerifiedAppURL = "vaiven://login?verified=1"

// SMTP configures the authenticated relay for account email.
type SMTP struct {
	Enabled         bool
	Host            string
	Port            int
	TLSMode         string
	From            string
	Username        Secret
	Password        Secret
	Timeout         time.Duration
	ChallengeSecret Secret
	// VerificationRequired impide entrar sin verificar el correo (spec 026,
	// EMAIL_VERIFICATION_REQUIRED; por defecto igual a SMTP_ENABLED).
	VerificationRequired bool
	// LinkBaseURL es la URL pública de la API para el enlace del correo
	// (EMAIL_LINK_BASE_URL, sin «/» final).
	LinkBaseURL string
	// VerifiedAppURL es a dónde lleva la página del enlace (EMAIL_VERIFIED_APP_URL).
	VerifiedAppURL string
	// VerifyExistingBefore es el corte de la spec 026 (RF-10): las cuentas
	// creadas antes quedan verificadas al arrancar (EMAIL_VERIFY_EXISTING_BEFORE).
	VerifyExistingBefore time.Time
}

func loadSMTP(r *reader, jwtSecret Secret) SMTP {
	cfg := SMTP{
		Enabled:         r.boolean("SMTP_ENABLED", false),
		ChallengeSecret: Secret(r.text("EMAIL_CHALLENGE_SECRET", "")),
	}
	if cfg.Enabled || cfg.ChallengeSecret != "" {
		switch {
		case len(cfg.ChallengeSecret) < 32:
			r.fail("EMAIL_CHALLENGE_SECRET", "debe tener al menos 32 bytes")
		case cfg.ChallengeSecret == jwtSecret:
			r.fail("EMAIL_CHALLENGE_SECRET", "debe ser distinto de JWT_ACCESS_SECRET")
		}
	}
	loadVerification(r, &cfg)
	if !cfg.Enabled {
		return cfg
	}

	cfg.Host = r.required("SMTP_HOST")
	if net.ParseIP(cfg.Host) == nil && strings.ContainsAny(cfg.Host, " \t\r\n\x00/:@[]\\") {
		r.fail("SMTP_HOST", "debe ser un nombre DNS o una IP sin puerto")
	}
	cfg.TLSMode = r.oneOf("SMTP_TLS_MODE", "starttls", "starttls", "implicit")
	port := 587
	if cfg.TLSMode == "implicit" {
		port = 465
	}
	cfg.Port = r.positiveInt("SMTP_PORT", port)
	if cfg.Port > 65535 {
		r.fail("SMTP_PORT", "debe ser menor o igual a 65535")
	}
	cfg.From = r.required("SMTP_FROM")
	if cfg.From != "" {
		if _, err := mail.ParseAddress(cfg.From); err != nil || strings.ContainsAny(cfg.From, "\r\n\x00") {
			r.fail("SMTP_FROM", "dirección de remitente inválida")
		}
	}
	cfg.Username = smtpCredential(r, "SMTP_USERNAME")
	cfg.Password = smtpCredential(r, "SMTP_PASSWORD")
	cfg.Timeout = r.duration("SMTP_TIMEOUT", 8*time.Second)
	if cfg.Timeout > 10*time.Second {
		r.fail("SMTP_TIMEOUT", "debe ser menor o igual a 10s")
	}
	return cfg
}

func smtpCredential(r *reader, key string) Secret {
	value, ok := r.lookup(key)
	if !ok || strings.TrimSpace(value) == "" {
		r.fail(key, "obligatoria")
	} else if strings.ContainsRune(value, 0) {
		r.fail(key, "credencial inválida")
	}
	return Secret(value)
}

// verifiedAppSchemes son los destinos permitidos tras verificar: la app
// (vaiven://), Expo Go en desarrollo (exp://, exps://) o una página https.
var verifiedAppSchemes = map[string]bool{"vaiven": true, "exp": true, "exps": true, "https": true}

// loadVerification lee la verificación obligatoria (spec 026, RF-01). Exige
// correo activo y una URL pública https para el enlace.
func loadVerification(r *reader, cfg *SMTP) {
	cfg.VerificationRequired = r.boolean("EMAIL_VERIFICATION_REQUIRED", cfg.Enabled)
	if cfg.VerificationRequired && !cfg.Enabled {
		r.fail("EMAIL_VERIFICATION_REQUIRED", "exige SMTP_ENABLED=true (sin correo nadie podría verificar)")
	}
	cfg.LinkBaseURL = strings.TrimRight(r.text("EMAIL_LINK_BASE_URL", ""), "/")
	if cfg.LinkBaseURL != "" && !validLinkBase(cfg.LinkBaseURL) {
		r.fail("EMAIL_LINK_BASE_URL", "debe ser https://<host>[:puerto] sin ruta ni query (http solo en localhost)")
	}
	if cfg.VerificationRequired && cfg.LinkBaseURL == "" {
		r.fail("EMAIL_LINK_BASE_URL", "obligatoria con EMAIL_VERIFICATION_REQUIRED=true")
	}
	cfg.VerifyExistingBefore = DefaultVerifyExistingBefore
	if raw, ok := r.value("EMAIL_VERIFY_EXISTING_BEFORE"); ok {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			r.fail("EMAIL_VERIFY_EXISTING_BEFORE", "debe ser una fecha RFC 3339, p. ej. 2026-12-02T12:00:00Z")
		}
		cfg.VerifyExistingBefore = t.UTC()
	}
	cfg.VerifiedAppURL = r.text("EMAIL_VERIFIED_APP_URL", DefaultVerifiedAppURL)
	if u, err := url.Parse(cfg.VerifiedAppURL); err != nil || !verifiedAppSchemes[u.Scheme] || strings.ContainsAny(cfg.VerifiedAppURL, "\"<>\r\n ") {
		r.fail("EMAIL_VERIFIED_APP_URL", "debe usar vaiven://, exp://, exps:// o https://")
	}
}

func validLinkBase(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		h := u.Hostname()
		return h == "localhost" || h == "127.0.0.1" || h == "::1"
	}
	return false
}
