package usecase

import (
	"context"
	"fmt"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

// LoginInput son las credenciales de inicio de sesión.
type LoginInput struct {
	Email    string
	Password string
}

// Login abre una sesión nueva (RF-04). Correo inexistente, contraseña
// incorrecta o cuenta dada de baja devuelven el mismo ErrInvalidCredentials,
// y en tiempo parecido, para no revelar si el correo tiene cuenta.
func (s *Service) Login(ctx context.Context, in LoginInput) (AuthResult, error) {
	email := domain.NormalizeEmail(in.Email)
	if email == "" || in.Password == "" || len(in.Password) > 4*domain.MaxPasswordLen {
		s.event(ctx, "auth.login_failed", "denied", "low", "unknown")
		return AuthResult{}, domain.ErrInvalidCredentials
	}

	var found *domain.User
	u, err := s.d.Users.ByEmail(ctx, email)
	switch {
	case err == nil:
		found = &u
	case domain.Is(err, domain.ErrUserNotFound):
	default:
		return AuthResult{}, fmt.Errorf("auth: login: %w", err)
	}

	ok, err := s.checkPassword(ctx, found, in.Password)
	if err != nil {
		return AuthResult{}, fmt.Errorf("auth: login: %w", err)
	}
	if !ok || !found.IsActive() {
		subject := "unknown"
		if found != nil {
			subject = "user:" + found.ID
		}
		s.event(ctx, "auth.login_failed", "denied", "low", subject)
		return AuthResult{}, domain.ErrInvalidCredentials
	}

	// Spec 026: sin correo verificado no se abre sesión (tampoco el segundo
	// factor); se le manda el enlace para verificar.
	if err := s.requireVerified(ctx, *found, true); err != nil {
		s.upgradeHash(ctx, found, in.Password)
		return AuthResult{}, err
	}
	if found.MFA.Enabled() {
		// Contraseña correcta, falta el segundo factor (spec 019, RF-05): sin
		// tokens de sesión hasta verificar el código. El inicio de sesión de un
		// administrador se audita al emitir la sesión (LoginMFA), no aquí.
		s.upgradeHash(ctx, found, in.Password)
		return s.startMFAChallenge(ctx, *found)
	}
	if err := s.auditAdminLogin(ctx, *found); err != nil {
		return AuthResult{}, err
	}
	tokens, err := s.issueSession(ctx, *found, "", false)
	if err != nil {
		return AuthResult{}, err
	}
	s.upgradeHash(ctx, found, in.Password)
	return AuthResult{User: *found, Tokens: tokens}, nil
}

// auditAdminLogin registra el inicio de sesión de un administrador (spec 020,
// RF-03) justo antes de emitir la sesión; si no se puede registrar, la sesión
// no se emite (503). Solo se audita el éxito: registrar los fallos de cuentas
// admin revelaría por tiempo de respuesta qué correos son de administradores;
// los fallos ya salen como auth.login_failed (spec 018, C-02).
func (s *Service) auditAdminLogin(ctx context.Context, u domain.User) error {
	if u.Role != domain.RoleAdmin {
		return nil
	}
	return s.d.Audit.Record(ctx, u.ID, audit.AdminLogin, u.ID, audit.Success)
}

// upgradeHash recalcula con los parámetros actuales el hash de una cuenta que
// acaba de iniciar sesión con un hash antiguo (auditoría 2026-11-07, N2). Solo
// ocurre con la contraseña correcta, así que no añade un canal de tiempo para
// intentos fallidos. Es una mejora oportunista: si falla (sin turno, base de
// datos), el login ya fue correcto y se reintenta en el próximo inicio de
// sesión; el hash anterior sigue siendo válido.
func (s *Service) upgradeHash(ctx context.Context, u *domain.User, password string) {
	if !s.d.Hasher.NeedsRehash(u.PasswordHash) {
		return
	}
	hash, err := s.d.Hasher.Hash(ctx, password)
	if err != nil {
		return
	}
	if swapped, err := s.d.Users.SwapPasswordHash(ctx, u.ID, u.PasswordHash, hash, s.now()); err != nil || !swapped {
		return
	}
	u.PasswordHash = hash
}
