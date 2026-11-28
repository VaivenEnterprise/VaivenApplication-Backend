package config

import (
	"net"
	"net/mail"
	"strings"
	"time"
)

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
