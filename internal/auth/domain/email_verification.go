package domain

import (
	"errors"
	"strings"

	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
)

// IssueEmailNotVerified es el detalle que la app usa para mostrar la pantalla
// «Revisa tu correo» (spec 026, RF-03).
const IssueEmailNotVerified = "email_not_verified"

// EmailVerified indica si la cuenta ya confirmó su correo (spec 023 y 026).
func (u User) EmailVerified() bool { return u.EmailVerifiedAt != nil }

// EmailNotVerified es el 403 de una cuenta sin verificar (spec 026, RF-03 y
// RF-04). masked es el correo enmascarado (MaskEmail); vacío omite la frase
// del envío.
func EmailNotVerified(masked string) *shared.Error {
	msg := "Verifica tu correo para entrar."
	if masked != "" {
		msg += " Te enviamos un enlace a " + masked + "."
	}
	e := shared.NewForbidden(msg)
	e.Details = []shared.Detail{{Field: "email", Issue: IssueEmailNotVerified}}
	return e
}

// IsEmailNotVerified indica si err es (o envuelve) el 403 de EmailNotVerified.
func IsEmailNotVerified(err error) bool {
	var de *shared.Error
	if !errors.As(err, &de) || de.Code != shared.CodeForbidden {
		return false
	}
	for _, d := range de.Details {
		if d.Field == "email" && d.Issue == IssueEmailNotVerified {
			return true
		}
	}
	return false
}

// MaskEmail oculta el correo para mostrarlo (RNF-02): la primera letra del
// usuario y el dominio completo, p. ej. «a***@gmail.com». Un valor sin «@»
// devuelve «***».
func MaskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 {
		return "***"
	}
	first := []rune(email[:at])[0]
	return string(first) + "***" + email[at:]
}
