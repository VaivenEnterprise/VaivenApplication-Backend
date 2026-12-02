package smtp

import (
	"io"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

func testSender(t *testing.T) *Sender {
	t.Helper()
	s, err := New(Config{Host: "mail.example.com", Port: 587, TLSMode: "starttls", From: "VAIVÉN <no-reply@example.com>",
		Username: "u", Password: "p", Timeout: time.Second})
	require.NoError(t, err)
	return s
}

// decodeQP decodifica todo el mensaje para revisar el contenido.
func decodeQP(t *testing.T, raw string) string {
	t.Helper()
	b, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(raw)))
	require.NoError(t, err)
	return string(b)
}

func TestVerificationMessageHasButton(t *testing.T) { // spec 026, RF-05
	s := testSender(t)
	to := &mail.Address{Address: "ana@example.com"}
	link := "https://api.example.com:8443/api/v1/auth/email-verification/link?t=abc.def.0123"
	raw, err := s.message(to, domain.PurposeEmailVerification, "01234567", link)
	require.NoError(t, err)
	require.Contains(t, raw, "Content-Type: multipart/alternative; boundary=")
	require.Contains(t, raw, "Content-Type: text/plain; charset=UTF-8")
	require.Contains(t, raw, "Content-Type: text/html; charset=UTF-8")
	body := decodeQP(t, raw)
	require.Contains(t, body, "Verificar mi correo")
	require.Contains(t, body, `href="https://api.example.com:8443/api/v1/auth/email-verification/link?t=abc.def.0123"`)
	require.Contains(t, body, "01234567")
	require.Contains(t, body, link) // también en texto plano

	// La recuperación de contraseña no lleva enlace (RF-11).
	raw, err = s.message(to, domain.PurposePasswordReset, "01234567", link)
	require.NoError(t, err)
	require.NotContains(t, raw, "multipart")
	require.NotContains(t, decodeQP(t, raw), "link?t=")

	// Sin enlace: el correo de siempre, solo con el código.
	raw, err = s.message(to, domain.PurposeEmailVerification, "01234567", "")
	require.NoError(t, err)
	require.NotContains(t, raw, "multipart")
}

func TestMessageRejectsUnsafeLinks(t *testing.T) {
	s := testSender(t)
	to := &mail.Address{Address: "ana@example.com"}
	for _, link := range []string{
		"javascript:alert(1)", "https://x.example.com/\r\nBcc: y@example.com", `https://x.example.com/"onclick`,
		"https://x.example.com/<script>", "ftp://x.example.com/a", "https:///sin-host", "https://x.example.com/a b",
	} {
		_, err := s.message(to, domain.PurposeEmailVerification, "01234567", link)
		require.Error(t, err, link)
	}
}
