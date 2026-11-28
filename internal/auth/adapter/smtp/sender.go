// Package smtp sends account codes through an authenticated SMTP relay.
package smtp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	stdsmtp "net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

// Config contains the connection and envelope settings for the relay.
type Config struct {
	Host, TLSMode, From, Username, Password string
	Port                                    int
	Timeout                                 time.Duration
}

// Sender delivers one code per connection with a deadline for the entire exchange.
type Sender struct {
	config    Config
	from      mail.Address
	tlsConfig *tls.Config
}

// New validates the relay configuration without opening a network connection.
func New(config Config) (*Sender, error) {
	from, err := mail.ParseAddress(config.From)
	if err != nil || strings.ContainsAny(config.From, "\r\n\x00") {
		return nil, errors.New("invalid SMTP sender address")
	}
	if config.Host == "" || strings.ContainsAny(config.Host, " \t\r\n\x00") ||
		config.Port < 1 || config.Port > 65535 || config.Timeout <= 0 ||
		config.Username == "" || config.Password == "" || strings.ContainsRune(config.Username, 0) || strings.ContainsRune(config.Password, 0) ||
		(config.TLSMode != "starttls" && config.TLSMode != "implicit") {
		return nil, errors.New("invalid SMTP relay configuration")
	}
	return &Sender{
		config: config,
		from:   *from,
		tlsConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			ServerName: config.Host,
		},
	}, nil
}

// Send delivers a Spanish account email. Relay replies can contain private
// data, so errors describe only the failed stage.
func (s *Sender) Send(ctx context.Context, to string, purpose domain.EmailPurpose, code string) error {
	recipient, err := mail.ParseAddress(to)
	if err != nil || recipient.Address != to || strings.ContainsAny(to, "\r\n\x00") {
		return errors.New("invalid SMTP recipient address")
	}
	message, err := s.message(recipient, purpose, code)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, s.config.Timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(s.config.Host, strconv.Itoa(s.config.Port)))
	if err != nil {
		return errors.New("SMTP connection failed")
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return errors.New("SMTP deadline setup failed")
	}
	transport := conn
	if s.config.TLSMode == "implicit" {
		tlsConn := tls.Client(conn, s.tlsConfig)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return errors.New("SMTP TLS handshake failed")
		}
		transport = tlsConn
	}
	client, err := stdsmtp.NewClient(transport, s.config.Host)
	if err != nil {
		return errors.New("SMTP greeting failed")
	}
	if s.config.TLSMode == "starttls" {
		if err := client.StartTLS(s.tlsConfig); err != nil {
			return errors.New("SMTP STARTTLS failed")
		}
	}
	auth := stdsmtp.PlainAuth("", s.config.Username, s.config.Password, s.config.Host)
	if err := client.Auth(auth); err != nil {
		return errors.New("SMTP authentication failed")
	}
	if err := client.Mail(s.from.Address); err != nil {
		return errors.New("SMTP sender rejected")
	}
	if err := client.Rcpt(recipient.Address); err != nil {
		return errors.New("SMTP recipient rejected")
	}
	data, err := client.Data()
	if err != nil {
		return errors.New("SMTP data command failed")
	}
	if _, err := data.Write([]byte(message)); err != nil {
		return errors.New("SMTP message write failed")
	}
	if err := data.Close(); err != nil {
		return errors.New("SMTP message rejected")
	}
	// DATA has been accepted. A failure while closing cannot undo delivery.
	_ = client.Quit()
	return nil
}

func (s *Sender) message(to *mail.Address, purpose domain.EmailPurpose, code string) (string, error) {
	if !domain.ValidEmailCode(code) {
		return "", errors.New("invalid email code")
	}
	var subject, action string
	switch purpose {
	case domain.PurposeEmailVerification:
		subject = "Verifica tu correo en VAIVÉN"
		action = "verificar tu correo"
	case domain.PurposePasswordReset:
		subject = "Restablece tu contraseña de VAIVÉN"
		action = "restablecer tu contraseña"
	default:
		return "", errors.New("invalid email purpose")
	}
	var message strings.Builder
	fmt.Fprintf(&message, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\n"+
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n",
		s.from.String(), to.String(), mime.QEncoding.Encode("UTF-8", subject), time.Now().UTC().Format(time.RFC1123Z))
	body := quotedprintable.NewWriter(&message)
	// strings.Builder writes never fail.
	_, _ = fmt.Fprintf(body, "Tu código para %s es %s.\r\n\r\nVence %d minutos después de solicitarlo. Si no lo solicitaste, ignora este correo.\r\n", action, code, int(domain.EmailCodeTTL/time.Minute))
	_ = body.Close()
	return message.String(), nil
}
