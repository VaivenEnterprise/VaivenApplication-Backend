// Package smtp sends account codes through an authenticated SMTP relay.
package smtp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html/template"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	stdsmtp "net/smtp"
	"net/url"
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
// link, if not empty, is the «Verificar mi correo» button URL (spec 026).
func (s *Sender) Send(ctx context.Context, to string, purpose domain.EmailPurpose, code, link string) error {
	recipient, err := mail.ParseAddress(to)
	if err != nil || recipient.Address != to || strings.ContainsAny(to, "\r\n\x00") {
		return errors.New("invalid SMTP recipient address")
	}
	message, err := s.message(recipient, purpose, code, link)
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

func (s *Sender) message(to *mail.Address, purpose domain.EmailPurpose, code, link string) (string, error) {
	if !domain.ValidEmailCode(code) {
		return "", errors.New("invalid email code")
	}
	if link != "" && !validLink(link) {
		return "", errors.New("invalid email link")
	}
	var subject, action string
	switch purpose {
	case domain.PurposeEmailVerification:
		subject = "Verifica tu correo en VAIVÉN"
		action = "verificar tu correo"
	case domain.PurposePasswordReset:
		subject = "Restablece tu contraseña de VAIVÉN"
		action = "restablecer tu contraseña"
		link = "" // la recuperación sigue siendo solo con código (spec 026, RF-11)
	default:
		return "", errors.New("invalid email purpose")
	}
	minutes := int(domain.EmailCodeTTL / time.Minute)
	var message strings.Builder
	fmt.Fprintf(&message, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\n",
		s.from.String(), to.String(), mime.QEncoding.Encode("UTF-8", subject), time.Now().UTC().Format(time.RFC1123Z))
	if link == "" {
		message.WriteString("Content-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
		writeQP(&message, fmt.Sprintf("Tu código para %s es %s.\r\n\r\nVence %d minutos después de solicitarlo. Si no lo solicitaste, ignora este correo.\r\n", action, code, minutes))
		return message.String(), nil
	}
	// Spec 026, RF-05: texto plano y HTML con el botón «Verificar mi correo».
	var html strings.Builder
	if err := verifyHTML.Execute(&html, verifyData{Link: link, Code: code, Minutes: minutes}); err != nil {
		return "", errors.New("email template failed")
	}
	boundary := "vaiven-" + code + "-alt"
	fmt.Fprintf(&message, "Content-Type: multipart/alternative; boundary=%q\r\n\r\n", boundary)
	fmt.Fprintf(&message, "--%s\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n", boundary)
	writeQP(&message, fmt.Sprintf("Para verificar tu correo en VAIVÉN abre este enlace:\r\n%s\r\n\r\nTambién puedes escribir el código %s en la app.\r\n\r\nVence en %d minutos. Si no creaste una cuenta, ignora este correo.\r\n", link, code, minutes))
	fmt.Fprintf(&message, "\r\n--%s\r\nContent-Type: text/html; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n", boundary)
	writeQP(&message, html.String())
	fmt.Fprintf(&message, "\r\n--%s--\r\n", boundary)
	return message.String(), nil
}

// writeQP escribe text en quoted-printable (strings.Builder nunca falla).
func writeQP(dst *strings.Builder, text string) {
	body := quotedprintable.NewWriter(dst)
	_, _ = body.Write([]byte(text))
	_ = body.Close()
}

// validLink acepta solo enlaces http(s) de una línea.
func validLink(link string) bool {
	if strings.ContainsAny(link, "\r\n\x00\" <>") {
		return false
	}
	u, err := url.Parse(link)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

type verifyData struct {
	Link    string
	Code    string
	Minutes int
}

// verifyHTML es el cuerpo HTML del correo de verificación. html/template
// escapa el enlace y el código.
var verifyHTML = template.Must(template.New("verify").Parse(`<!doctype html>
<html lang="es"><body style="margin:0;padding:24px;background:#FAF6F0;font-family:Arial,Helvetica,sans-serif;color:#1c1715">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr><td align="center">
<table role="presentation" width="480" cellpadding="0" cellspacing="0" style="max-width:480px;background:#ffffff;border-radius:12px;padding:32px">
<tr><td style="font-size:22px;font-weight:bold;padding-bottom:12px">Verifica tu correo</td></tr>
<tr><td style="font-size:16px;line-height:24px;padding-bottom:24px">Toca el botón para confirmar tu correo y volver a VAIVÉN a iniciar sesión.</td></tr>
<tr><td align="center" style="padding-bottom:24px"><a href="{{.Link}}" style="display:inline-block;background:#1c1715;color:#ffffff;text-decoration:none;font-weight:bold;font-size:16px;padding:14px 28px;border-radius:8px">Verificar mi correo</a></td></tr>
<tr><td style="font-size:14px;line-height:20px;color:#5a514c">Si el botón no funciona, también puedes escribir este código en la app: <strong>{{.Code}}</strong>. Vence en {{.Minutes}} minutos.</td></tr>
<tr><td style="font-size:12px;line-height:18px;color:#8a817c;padding-top:16px">Si no creaste una cuenta en VAIVÉN, ignora este correo.</td></tr>
</table></td></tr></table></body></html>
`))
