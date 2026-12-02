package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

// fakeVerifier registra a quién se le pidió el correo de verificación.
type fakeVerifier struct {
	ids []string
	err error
}

func (f *fakeVerifier) RequestVerification(_ context.Context, userID string) error {
	f.ids = append(f.ids, userID)
	return f.err
}

// requireOn activa la verificación obligatoria en un servicio ya creado.
func requireOn(svc *Service, v *fakeVerifier) {
	svc.d.VerificationRequired, svc.d.Verifier = true, v
}

func markVerified(e *env, id string) {
	u := e.users.byID[id]
	now := e.now
	u.EmailVerifiedAt = &now
	e.users.byID[id] = u
}

func TestNewServiceNeedsVerifierWhenRequired(t *testing.T) {
	e := newEnv(t)
	d := e.svc.d
	d.VerificationRequired, d.Verifier = true, nil
	if _, err := NewService(d); err == nil {
		t.Error("sin Verifier la obligación no se puede activar")
	}
}

func TestRegisterWithoutSessionWhenRequired(t *testing.T) { // RF-02, CA-01
	v := &fakeVerifier{}
	e := newEnv(t, func(d *Deps) { d.VerificationRequired, d.Verifier = true, v })
	res, err := e.svc.Register(context.Background(), validRegister())
	if err != nil {
		t.Fatal(err)
	}
	if !res.VerificationRequired || res.Tokens.AccessToken != "" || res.Tokens.RefreshToken != "" || res.User.ID == "" {
		t.Errorf("registro = %+v", res)
	}
	if len(v.ids) != 1 || v.ids[0] != res.User.ID {
		t.Errorf("correo de verificación = %v", v.ids)
	}
	if len(e.refresh.byHash) != 0 {
		t.Error("no debe crearse sesión")
	}

	// Si no se pudo encolar el correo, la cuenta igual se crea (lo recibe al entrar).
	v.err = errors.New("cola caída")
	in := validRegister()
	in.Email = "otra@example.com"
	if res, err := e.svc.Register(context.Background(), in); err != nil || !res.VerificationRequired {
		t.Errorf("registro con cola caída = %+v, %v", res, err)
	}
}

func TestLoginBlockedUntilVerified(t *testing.T) { // RF-03, CA-02, CA-03
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	v := &fakeVerifier{}
	requireOn(e.svc, v)

	_, err := e.svc.Login(ctx, LoginInput{Email: reg.User.Email, Password: "una-contrasena-larga"})
	if !domain.IsEmailNotVerified(err) {
		t.Fatalf("login sin verificar = %v", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "a***@example.com") || strings.Contains(msg, reg.User.Email) {
		t.Errorf("el mensaje debe enmascarar el correo: %q", msg)
	}
	if len(v.ids) != 1 || v.ids[0] != reg.User.ID {
		t.Errorf("debe mandarse el correo: %v", v.ids)
	}

	// Contraseña incorrecta: 401 de siempre y sin correo (no revela nada).
	if _, err := e.svc.Login(ctx, LoginInput{Email: reg.User.Email, Password: "otra-contrasena-mala"}); !domain.Is(err, domain.ErrInvalidCredentials) {
		t.Errorf("contraseña incorrecta = %v", err)
	}
	if len(v.ids) != 1 {
		t.Error("con contraseña incorrecta no se manda correo")
	}

	// Un fallo al encolar no cambia la respuesta.
	v.err = errors.New("cola caída")
	if _, err := e.svc.Login(ctx, LoginInput{Email: reg.User.Email, Password: "una-contrasena-larga"}); !domain.IsEmailNotVerified(err) {
		t.Errorf("con la cola caída = %v", err)
	}

	// Verificada: entra.
	markVerified(e, reg.User.ID)
	res, err := e.svc.Login(ctx, LoginInput{Email: reg.User.Email, Password: "una-contrasena-larga"})
	if err != nil || res.Tokens.AccessToken == "" {
		t.Errorf("login verificado = %+v, %v", res, err)
	}
}

func TestRefreshBlockedUntilVerified(t *testing.T) { // RF-04, CA-05
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t) // sesión de antes de la obligación
	v := &fakeVerifier{}
	requireOn(e.svc, v)
	if _, err := e.svc.Refresh(ctx, reg.Tokens.RefreshToken); !domain.IsEmailNotVerified(err) {
		t.Fatalf("refresh sin verificar = %v", err)
	}
	if len(v.ids) != 0 {
		t.Error("refresh no manda correo (lo hace el login)")
	}

	// Con la cuenta verificada, una sesión nueva sí se renueva.
	markVerified(e, reg.User.ID)
	res, err := e.svc.Login(ctx, LoginInput{Email: reg.User.Email, Password: "una-contrasena-larga"})
	if err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(time.Minute)
	if _, err := e.svc.Refresh(ctx, res.Tokens.RefreshToken); err != nil {
		t.Errorf("refresh verificado = %v", err)
	}
}

func TestVerificationNotRequiredKeepsOldBehavior(t *testing.T) { // CA-07
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	if reg.VerificationRequired || reg.Tokens.AccessToken == "" {
		t.Errorf("registro sin obligación = %+v", reg)
	}
	if _, err := e.svc.Login(ctx, LoginInput{Email: reg.User.Email, Password: "una-contrasena-larga"}); err != nil {
		t.Errorf("login sin obligación = %v", err)
	}
}

func TestLoginMFABlockedUntilVerified(t *testing.T) { // RF-04, CA-05
	ctx := context.Background()
	m := newMFAEnv(t)
	secret, _ := m.enroll(t)
	m.now = m.now.Add(domain.TOTPPeriod)
	challenge := m.login(t) // reto MFA emitido antes de la obligación
	requireOn(m.svc, &fakeVerifier{})
	if _, err := m.svc.LoginMFA(ctx, LoginMFAInput{Token: challenge.MFAToken, Code: m.code(secret)}); !domain.IsEmailNotVerified(err) {
		t.Fatalf("login MFA sin verificar = %v", err)
	}
	// El login con contraseña tampoco llega al reto MFA.
	if _, err := m.svc.Login(ctx, LoginInput{Email: m.user.Email, Password: "una-contrasena-larga"}); !domain.IsEmailNotVerified(err) {
		t.Errorf("login con MFA sin verificar = %v", err)
	}
	markVerified(m.env, m.user.ID)
	ch := m.login(t)
	if !ch.MFARequired {
		t.Fatal("verificada, debe pedir el segundo factor")
	}
	m.now = m.now.Add(domain.TOTPPeriod)
	if _, err := m.svc.LoginMFA(ctx, LoginMFAInput{Token: ch.MFAToken, Code: m.code(secret)}); err != nil {
		t.Errorf("login MFA verificado = %v", err)
	}
}
