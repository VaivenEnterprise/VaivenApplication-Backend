package config

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func smtpEnv() env {
	e := valid()
	e["SMTP_ENABLED"] = "true"
	e["SMTP_HOST"] = "mail.example.com"
	e["SMTP_FROM"] = "VAIVÉN <sender@example.com>"
	e["SMTP_USERNAME"] = "test-relay-account"
	e["SMTP_PASSWORD"] = "test-relay-credential"
	e["EMAIL_CHALLENGE_SECRET"] = strings.Repeat("s", 32)
	e["EMAIL_LINK_BASE_URL"] = "https://api.example.com:8443"
	return e
}

func TestSMTPDisabledByDefault(t *testing.T) {
	e := valid()
	cfg, err := load(e.lookup)
	require.NoError(t, err)
	require.False(t, cfg.SMTP.Enabled)

	e["SMTP_HOST"] = "not used"
	e["EMAIL_CHALLENGE_SECRET"] = strings.Repeat("s", 32)
	cfg, err = load(e.lookup)
	require.NoError(t, err)
	require.Equal(t, e["EMAIL_CHALLENGE_SECRET"], cfg.SMTP.ChallengeSecret.Reveal())
}

func TestSMTPEnabledDefaultsAndSecrets(t *testing.T) {
	e := smtpEnv()
	cfg, err := load(e.lookup)
	require.NoError(t, err)
	require.True(t, cfg.SMTP.Enabled)
	require.Equal(t, "starttls", cfg.SMTP.TLSMode)
	require.Equal(t, 587, cfg.SMTP.Port)
	require.Equal(t, 8*time.Second, cfg.SMTP.Timeout)
	for _, key := range []string{"SMTP_USERNAME", "SMTP_PASSWORD", "EMAIL_CHALLENGE_SECRET"} {
		require.NotContains(t, fmt.Sprintf("%#v", cfg.SMTP), e[key])
	}

	e["SMTP_TLS_MODE"] = "implicit"
	e["SMTP_TIMEOUT"] = "3s"
	e["SMTP_PASSWORD"] = " spaces are significant "
	cfg, err = load(e.lookup)
	require.NoError(t, err)
	require.Equal(t, 465, cfg.SMTP.Port)
	require.Equal(t, 3*time.Second, cfg.SMTP.Timeout)
	require.Equal(t, e["SMTP_PASSWORD"], cfg.SMTP.Password.Reveal())
}

func TestSMTPInvalidSettings(t *testing.T) {
	for _, test := range []struct{ key, value string }{
		{"SMTP_ENABLED", "maybe"},
		{"SMTP_HOST", ""},
		{"SMTP_HOST", "smtp://mail.example.com"},
		{"SMTP_PORT", "70000"},
		{"SMTP_TLS_MODE", "plaintext"},
		{"SMTP_FROM", "sender@example.com\r\nBcc: hidden@example.com"},
		{"SMTP_USERNAME", ""},
		{"SMTP_PASSWORD", ""},
		{"SMTP_TIMEOUT", "11s"},
		{"EMAIL_CHALLENGE_SECRET", "too short"},
		{"EMAIL_CHALLENGE_SECRET", jwtSecret},
	} {
		t.Run(test.key, func(t *testing.T) {
			e := smtpEnv()
			e[test.key] = test.value
			_, err := load(e.lookup)
			require.ErrorContains(t, err, test.key)
		})
	}
}

func TestEmailVerificationRequiredConfig(t *testing.T) { // spec 026, RF-01
	// Por defecto sigue a SMTP_ENABLED.
	cfg, err := load(valid().lookup)
	require.NoError(t, err)
	require.False(t, cfg.SMTP.VerificationRequired)
	require.Equal(t, DefaultVerifiedAppURL, cfg.SMTP.VerifiedAppURL)

	e := smtpEnv()
	e["EMAIL_LINK_BASE_URL"] = "https://api.example.com:8443/"
	cfg, err = load(e.lookup)
	require.NoError(t, err)
	require.True(t, cfg.SMTP.VerificationRequired)
	require.Equal(t, "https://api.example.com:8443", cfg.SMTP.LinkBaseURL)

	e["EMAIL_VERIFICATION_REQUIRED"] = "false"
	delete(e, "EMAIL_LINK_BASE_URL")
	cfg, err = load(e.lookup)
	require.NoError(t, err)
	require.False(t, cfg.SMTP.VerificationRequired)

	e = smtpEnv()
	e["EMAIL_VERIFIED_APP_URL"] = "exp://192.168.1.5:8081/--/login"
	cfg, err = load(e.lookup)
	require.NoError(t, err)
	require.Equal(t, "exp://192.168.1.5:8081/--/login", cfg.SMTP.VerifiedAppURL)

	local := smtpEnv()
	local["EMAIL_LINK_BASE_URL"] = "http://localhost:8080"
	_, err = load(local.lookup)
	require.NoError(t, err)

	bad := map[string]env{
		"obligatoria sin correo": func() env {
			e := valid()
			e["EMAIL_VERIFICATION_REQUIRED"] = "true"
			return e
		}(),
		"sin enlace": func() env { e := smtpEnv(); delete(e, "EMAIL_LINK_BASE_URL"); return e }(),
		"http público": func() env {
			e := smtpEnv()
			e["EMAIL_LINK_BASE_URL"] = "http://api.example.com"
			return e
		}(),
		"con ruta": func() env {
			e := smtpEnv()
			e["EMAIL_LINK_BASE_URL"] = "https://api.example.com/x"
			return e
		}(),
		"javascript": func() env {
			e := smtpEnv()
			e["EMAIL_VERIFIED_APP_URL"] = "javascript:alert(1)"
			return e
		}(),
		"comillas": func() env {
			e := smtpEnv()
			e["EMAIL_VERIFIED_APP_URL"] = "https://x.example.com/\"onload"
			return e
		}(),
	}
	for name, e := range bad {
		_, err := load(e.lookup)
		require.Error(t, err, name)
		require.Contains(t, err.Error(), "EMAIL_", name)
	}
}

func TestVerifyExistingBeforeConfig(t *testing.T) { // spec 026, RF-10
	cfg, err := load(smtpEnv().lookup)
	require.NoError(t, err)
	require.True(t, cfg.SMTP.VerifyExistingBefore.Equal(DefaultVerifyExistingBefore))

	e := smtpEnv()
	e["EMAIL_VERIFY_EXISTING_BEFORE"] = "2026-12-03T08:30:00-06:00"
	cfg, err = load(e.lookup)
	require.NoError(t, err)
	require.Equal(t, time.Date(2026, 12, 3, 14, 30, 0, 0, time.UTC), cfg.SMTP.VerifyExistingBefore)

	e["EMAIL_VERIFY_EXISTING_BEFORE"] = "ayer"
	_, err = load(e.lookup)
	require.ErrorContains(t, err, "EMAIL_VERIFY_EXISTING_BEFORE")
}
