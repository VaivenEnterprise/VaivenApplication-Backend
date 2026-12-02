package usecase

import (
	"context"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

// Verifier encola el correo de verificación de una cuenta (spec 026). Lo
// implementa EmailService; el envío respeta su reenvío mínimo de 1 minuto.
type Verifier interface {
	RequestVerification(ctx context.Context, userID string) error
}

// requireVerified aplica la verificación obligatoria (spec 026, RF-03 y
// RF-04): con EMAIL_VERIFICATION_REQUIRED, una cuenta sin verificar no abre
// sesión. Con send, además le manda (o reenvía) el correo con el enlace; un
// fallo al encolarlo no cambia la respuesta (puede pedirlo con resend).
func (s *Service) requireVerified(ctx context.Context, u domain.User, send bool) error {
	if !s.d.VerificationRequired || u.EmailVerified() {
		return nil
	}
	if send {
		if err := s.d.Verifier.RequestVerification(ctx, u.ID); err != nil {
			s.event(ctx, "auth.verification_queue_failed", "error", "low", "user:"+u.ID)
		}
	}
	s.event(ctx, "auth.login_unverified", "denied", "low", "user:"+u.ID)
	return domain.EmailNotVerified(domain.MaskEmail(u.Email))
}
