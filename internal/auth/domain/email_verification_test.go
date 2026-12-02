package domain

import (
	"errors"
	"fmt"
	"testing"
	"time"

	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
)

func TestEmailVerified(t *testing.T) {
	u := User{}
	if u.EmailVerified() {
		t.Error("sin fecha no está verificado")
	}
	now := time.Now()
	u.EmailVerifiedAt = &now
	if !u.EmailVerified() {
		t.Error("con fecha está verificado")
	}
}

func TestMaskEmail(t *testing.T) { // RNF-02
	cases := map[string]string{
		"ana@gmail.com":       "a***@gmail.com",
		"ñandu.x@example.com": "ñ***@example.com",
		"a@b.mx":              "a***@b.mx",
		"sin-arroba":          "***",
		"@dominio.com":        "***",
		"usuario@":            "***",
		"":                    "***",
	}
	for in, want := range cases {
		if got := MaskEmail(in); got != want {
			t.Errorf("MaskEmail(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEmailNotVerifiedError(t *testing.T) { // RF-03
	e := EmailNotVerified("a***@gmail.com")
	if e.Code != shared.CodeForbidden || e.Message != "Verifica tu correo para entrar. Te enviamos un enlace a a***@gmail.com." {
		t.Errorf("error = %+v", e)
	}
	if len(e.Details) != 1 || e.Details[0].Field != "email" || e.Details[0].Issue != IssueEmailNotVerified {
		t.Errorf("detalles = %+v", e.Details)
	}
	if m := EmailNotVerified("").Message; m != "Verifica tu correo para entrar." {
		t.Errorf("sin correo = %q", m)
	}
	if !IsEmailNotVerified(fmt.Errorf("x: %w", e)) {
		t.Error("debe reconocerse envuelto")
	}
	if IsEmailNotVerified(ErrForbiddenRole) || IsEmailNotVerified(errors.New("x")) || IsEmailNotVerified(nil) {
		t.Error("otros errores no son email_not_verified")
	}
	// Cada llamada devuelve un error nuevo: no se comparte estado.
	EmailNotVerified("x").Details[0].Issue = "otro"
	if EmailNotVerified("y").Details[0].Issue != IssueEmailNotVerified {
		t.Error("los detalles no deben compartirse")
	}
}
