package usecase

import (
	"context"
	"fmt"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

// maxRefreshTokenLen acota el token recibido antes de calcular su hash.
const maxRefreshTokenLen = 128

// Refresh canjea un refresh token por un par nuevo de la misma familia (RF-05,
// plan P-04). El token canjeado queda usado; si vuelve a llegar, se revoca
// toda la familia y se responde ErrInvalidSession (CA-03).
func (s *Service) Refresh(ctx context.Context, token string) (Tokens, error) {
	rt, err := s.findRefresh(ctx, token)
	if err != nil {
		return Tokens{}, err
	}
	now := s.now()

	if rt.Reused() {
		return Tokens{}, s.reuseDetected(ctx, rt)
	}
	if !rt.Usable(now) {
		return Tokens{}, domain.ErrInvalidSession
	}
	ok, err := s.d.Refresh.MarkUsed(ctx, rt.ID, now)
	if err != nil {
		return Tokens{}, fmt.Errorf("auth: refresh: %w", err)
	}
	if !ok {
		// Otra petición lo canjeó al mismo tiempo: se trata como reutilización.
		return Tokens{}, s.reuseDetected(ctx, rt)
	}

	u, err := s.d.Users.ByID(ctx, rt.UserID)
	if err != nil && !domain.Is(err, domain.ErrUserNotFound) {
		return Tokens{}, fmt.Errorf("auth: refresh: %w", err)
	}
	if err != nil || !u.IsActive() {
		return Tokens{}, s.revokeFamily(ctx, rt.UserID, rt.FamilyID)
	}
	if rt.CredentialGeneration != u.CredentialGeneration {
		return Tokens{}, domain.ErrInvalidSession
	}
	// Spec 026, RF-04: una sesión anterior de una cuenta sin verificar ya no se
	// renueva; la persona pasa por el login, que le manda el correo.
	if err := s.requireVerified(ctx, u, false); err != nil {
		return Tokens{}, err
	}
	return s.issueSession(ctx, u, rt.FamilyID, rt.MFA)
}

// findRefresh busca un refresh token por su hash. Un token vacío, demasiado
// largo o desconocido es ErrInvalidSession.
func (s *Service) findRefresh(ctx context.Context, token string) (domain.RefreshToken, error) {
	if token == "" || len(token) > maxRefreshTokenLen {
		return domain.RefreshToken{}, domain.ErrInvalidSession
	}
	rt, err := s.d.Refresh.ByHash(ctx, s.d.HashRefresh(token))
	if err != nil {
		if domain.Is(err, domain.ErrInvalidSession) {
			return domain.RefreshToken{}, domain.ErrInvalidSession
		}
		return domain.RefreshToken{}, fmt.Errorf("auth: buscar refresh token: %w", err)
	}
	return rt, nil
}

// revokeFamily revoca la familia y devuelve ErrInvalidSession, o el error de
// la revocación si falló (para no ocultar que la familia sigue abierta).
// revokeFamily revoca la familia de refresh (MongoDB) y los tokens de acceso
// de esa sesión (Redis), y registra auth.family_revoked.
func (s *Service) revokeFamily(ctx context.Context, userID, familyID string) error {
	if err := s.d.Refresh.RevokeFamily(ctx, familyID, s.now()); err != nil {
		return fmt.Errorf("auth: revocar familia: %w", err)
	}
	if err := s.revokeSessionAccess(ctx, familyID); err != nil {
		return err
	}
	s.event(ctx, "auth.family_revoked", "revoked", "medium", "user:"+userID)
	return domain.ErrInvalidSession
}

// reuseDetected atiende un refresh token reutilizado: evento de seguridad,
// revocación de la familia y registro en la bitácora (spec 020, RF-03). El
// registro es de mejor esfuerzo: la respuesta es 401 de todos modos y la
// revocación no debe esperar a la bitácora; un fallo al escribirlo se avisa.
func (s *Service) reuseDetected(ctx context.Context, rt domain.RefreshToken) error {
	s.event(ctx, "auth.refresh_reuse", "denied", "high", "user:"+rt.UserID)
	err := s.revokeFamily(ctx, rt.UserID, rt.FamilyID)
	s.d.Audit.BestEffort(ctx, rt.UserID, audit.RefreshReuse, rt.UserID, audit.Denied)
	return err
}
