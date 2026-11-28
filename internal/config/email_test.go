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
