package smtp

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

func TestSendOverTLS(t *testing.T) {
	for _, test := range []struct {
		mode    string
		purpose domain.EmailPurpose
		action  string
	}{
		{"starttls", domain.PurposeEmailVerification, "verificar tu correo"},
		{"implicit", domain.PurposePasswordReset, "restablecer tu"},
	} {
		t.Run(test.mode, func(t *testing.T) {
			sender, relay := testRelay(t, test.mode, true, false)
			err := sender.Send(t.Context(), "owner@example.com", test.purpose, "01234567", "")
			require.NoError(t, err)
			select {
			case message := <-relay:
				require.Contains(t, message, "01234567")
				require.Contains(t, message, test.action)
				require.Contains(t, message, "Content-Transfer-Encoding: quoted-printable")
			case <-time.After(time.Second):
				t.Fatal("SMTP message was not received")
			}
		})
	}
}

func TestSendRejectsUntrustedTLSAndSanitizesReplies(t *testing.T) {
	sender, _ := testRelay(t, "implicit", false, false)
	err := sender.Send(t.Context(), "owner@example.com", domain.PurposePasswordReset, "01234567", "")
	require.ErrorContains(t, err, "SMTP TLS handshake failed")

	sender, _ = testRelay(t, "starttls", true, true)
	err = sender.Send(t.Context(), "owner@example.com", domain.PurposePasswordReset, "01234567", "")
	require.EqualError(t, err, "SMTP recipient rejected")
}

func TestSendRejectsInvalidMessageAndHonorsDeadline(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	sender, err := New(relayConfig(listener, "starttls"))
	require.NoError(t, err)
	require.ErrorContains(t, sender.Send(t.Context(), "owner@example.com\r\nBcc: hidden@example.com", domain.PurposeEmailVerification, "01234567", ""), "invalid SMTP recipient")
	require.ErrorContains(t, sender.Send(t.Context(), "owner@example.com", domain.PurposePasswordReset, "bad-code", ""), "invalid email code")

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	require.Error(t, sender.Send(ctx, "owner@example.com", domain.PurposePasswordReset, "01234567", ""))
	<-ctx.Done()
	require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	_, err := New(Config{From: "Sender <sender@example.com>\r\nBcc: hidden@example.com"})
	require.ErrorContains(t, err, "invalid SMTP sender")
	_, err = New(Config{From: "sender@example.com", TLSMode: "off"})
	require.ErrorContains(t, err, "invalid SMTP relay configuration")
}

func relayConfig(listener net.Listener, mode string) Config {
	return Config{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, TLSMode: mode,
		From: "VAIVÉN <sender@example.com>", Username: "test-account", Password: "test-credential", Timeout: 2 * time.Second}
}

func testRelay(t *testing.T, mode string, trusted, rejectRecipient bool) (*Sender, <-chan string) {
	t.Helper()
	certServer := httptest.NewTLSServer(nil)
	t.Cleanup(certServer.Close)
	certs := certServer.TLS.Certificates
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	sender, err := New(relayConfig(listener, mode))
	require.NoError(t, err)
	if trusted {
		pool := x509.NewCertPool()
		pool.AddCert(certServer.Certificate())
		sender.tlsConfig.RootCAs = pool
	}
	messages := make(chan string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		config := &tls.Config{Certificates: certs, MinVersion: tls.VersionTLS12}
		secured := mode == "implicit"
		if secured {
			conn = tls.Server(conn, config)
		}
		reader := textproto.NewReader(bufio.NewReader(conn))
		if _, err := fmt.Fprint(conn, "220 localhost ready\r\n"); err != nil {
			return
		}
		for {
			line, err := reader.ReadLine()
			if err != nil {
				return
			}
			var reply string
			switch {
			case strings.HasPrefix(line, "EHLO") && secured:
				reply = "250-localhost\r\n250 AUTH PLAIN\r\n"
			case strings.HasPrefix(line, "EHLO"):
				reply = "250-localhost\r\n250 STARTTLS\r\n"
			case line == "STARTTLS":
				if _, err := fmt.Fprint(conn, "220 ready for TLS\r\n"); err != nil {
					return
				}
				conn = tls.Server(conn, config)
				reader = textproto.NewReader(bufio.NewReader(conn))
				secured = true
				continue
			case secured && strings.HasPrefix(line, "AUTH PLAIN "):
				reply = "235 authenticated\r\n"
			case secured && strings.HasPrefix(line, "RCPT TO:") && rejectRecipient:
				reply = "550 rejected owner@example.com\r\n"
			case secured && (strings.HasPrefix(line, "MAIL FROM:") || strings.HasPrefix(line, "RCPT TO:")):
				reply = "250 accepted\r\n"
			case secured && line == "DATA":
				if _, err := fmt.Fprint(conn, "354 send message\r\n"); err != nil {
					return
				}
				message, err := reader.ReadDotBytes()
				if err != nil {
					return
				}
				messages <- string(message)
				reply = "250 accepted\r\n"
			case line == "QUIT":
				_, _ = fmt.Fprint(conn, "221 bye\r\n")
				return
			default:
				reply = "500 unexpected command\r\n"
			}
			if _, err := fmt.Fprint(conn, reply); err != nil {
				return
			}
		}
	}()
	return sender, messages
}
