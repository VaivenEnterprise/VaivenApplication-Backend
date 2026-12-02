package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

// MFAAttemptWindow es la ventana del límite de intentos de código por cuenta.
const MFAAttemptWindow = 15 * time.Minute

// ErrMFATooManyAttempts indica demasiados intentos de código para la cuenta. La
// capa HTTP lo traduce a 429 rate_limited (no es un error de dominio).
var ErrMFATooManyAttempts = errors.New("auth: demasiados intentos de verificación")

// MFAEnrollment es lo que recibe quien inicia el enrolamiento. La URI lleva el
// secreto y solo se entrega esta vez (RF-01, RF-02).
type MFAEnrollment struct {
	OTPAuthURI string
	ExpiresIn  time.Duration
}

// LoginMFAInput es el segundo paso del inicio de sesión.
type LoginMFAInput struct {
	Token string // mfaToken devuelto por Login
	Code  string // código TOTP o de recuperación
}

func (s *Service) mfaReady() error {
	if s.d.MFA == nil || s.d.Cipher == nil {
		return domain.ErrMFAUnavailable
	}
	return nil
}

// mfaAllow cuenta un intento de código para la cuenta y dice si aún cabe en la
// ventana. Con Redis caído usa el respaldo local; sin ninguno deja pasar (el
// límite protege, no corta el servicio; Art. XIV.2).
func (s *Service) mfaAllow(ctx context.Context, userID string) bool {
	key := "mfa-verify:" + userID
	if s.d.Limiter != nil {
		ok, err := s.d.Limiter.Allow(ctx, key, s.d.MFAAttemptsPerAccount, MFAAttemptWindow)
		if err == nil {
			return ok
		}
	}
	if s.d.LimiterFallback != nil {
		if ok, err := s.d.LimiterFallback.Allow(ctx, key, s.d.MFAAttemptsPerAccount, MFAAttemptWindow); err == nil {
			return ok
		}
	}
	return true
}

func challengeHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// splitMFAToken separa el id de la cuenta del mfaToken («<id>.<aleatorio>»).
func splitMFAToken(token string) (string, bool) {
	id, rest, ok := strings.Cut(token, ".")
	if !ok || id == "" || rest == "" || len(token) > 128 {
		return "", false
	}
	return id, true
}

// startMFAChallenge responde al login con contraseña correcta y factor activo:
// guarda un mfaToken de un solo uso y de vida corta (solo su hash) y no emite
// tokens de sesión.
func (s *Service) startMFAChallenge(ctx context.Context, u domain.User) (AuthResult, error) {
	if err := s.mfaReady(); err != nil {
		return AuthResult{}, err
	}
	rnd, err := randomID()
	if err != nil {
		return AuthResult{}, fmt.Errorf("auth: mfaToken: %w", err)
	}
	token := u.ID + "." + rnd
	now := s.now()
	err = s.d.MFA.AddMFAChallenge(ctx, u.ID, domain.MFAChallenge{
		Hash: challengeHash(token), ExpiresAt: now.Add(domain.MFAChallengeTTL),
	}, domain.MFAMaxChallenges)
	if err != nil {
		return AuthResult{}, fmt.Errorf("auth: guardar mfaToken: %w", err)
	}
	return AuthResult{MFARequired: true, MFAToken: token, MFAExpiresIn: domain.MFAChallengeTTL}, nil
}

// verifyFactor comprueba un código TOTP o de recuperación de una cuenta con el
// factor activo y lo consume. Devuelve «totp» o «recovery» si es válido. El
// anti-replay (RF-03) es atómico en MongoDB: dos envíos simultáneos del mismo
// código no pasan los dos.
func (s *Service) verifyFactor(ctx context.Context, u domain.User, code string) (string, bool, error) {
	subject := "user:" + u.ID
	switch {
	case domain.IsTOTPCode(code):
		secret, err := s.d.Cipher.Decrypt(u.MFA.Secret, u.ID)
		if err != nil {
			return "", false, fmt.Errorf("auth: descifrar secreto de MFA: %w", err)
		}
		step, ok := domain.MatchTOTP(secret, code, s.now())
		if !ok {
			s.event(ctx, "mfa.failed", "denied", "medium", subject)
			return "", false, nil
		}
		advanced, err := s.d.MFA.AdvanceMFAStep(ctx, u.ID, step)
		if err != nil {
			return "", false, fmt.Errorf("auth: anti-replay de MFA: %w", err)
		}
		if !advanced {
			s.event(ctx, "mfa.failed", "replayed", "high", subject)
			return "", false, nil
		}
		return "totp", true, nil
	case domain.IsRecoveryCode(code):
		used, err := s.d.MFA.ConsumeRecoveryCode(ctx, u.ID, domain.HashRecoveryCode(code))
		if err != nil {
			return "", false, fmt.Errorf("auth: código de recuperación: %w", err)
		}
		if !used {
			s.event(ctx, "mfa.failed", "denied", "medium", subject)
			return "", false, nil
		}
		s.event(ctx, "mfa.recovery_used", "success", "high", subject)
		return "recovery", true, nil
	}
	s.event(ctx, "mfa.failed", "denied", "low", subject)
	return "", false, nil
}

// LoginMFA es el segundo paso del inicio de sesión (RF-05): canjea un mfaToken
// y un código por una sesión con amr ["pwd","otp"].
func (s *Service) LoginMFA(ctx context.Context, in LoginMFAInput) (AuthResult, error) {
	if err := s.mfaReady(); err != nil {
		return AuthResult{}, err
	}
	id, ok := splitMFAToken(in.Token)
	if !ok {
		return AuthResult{}, domain.ErrInvalidMFAToken
	}
	u, err := s.d.Users.ByID(ctx, id)
	if err != nil {
		if domain.Is(err, domain.ErrUserNotFound) {
			return AuthResult{}, domain.ErrInvalidMFAToken
		}
		return AuthResult{}, fmt.Errorf("auth: login mfa: %w", err)
	}
	hash := challengeHash(in.Token)
	now := s.now()
	var ch *domain.MFAChallenge
	for i := range u.MFA.Challenges {
		if u.MFA.Challenges[i].Hash == hash {
			ch = &u.MFA.Challenges[i]
		}
	}
	if ch == nil || !now.Before(ch.ExpiresAt) || !u.IsActive() || !u.MFA.Enabled() {
		return AuthResult{}, domain.ErrInvalidMFAToken
	}
	if !s.mfaAllow(ctx, u.ID) {
		s.event(ctx, "ratelimit.blocked", "blocked", "medium", "user:"+u.ID)
		return AuthResult{}, ErrMFATooManyAttempts
	}
	_, valid, err := s.verifyFactor(ctx, u, strings.TrimSpace(in.Code))
	if err != nil {
		return AuthResult{}, err
	}
	if !valid {
		if err := s.d.MFA.FailMFAChallenge(ctx, u.ID, hash); err != nil {
			return AuthResult{}, fmt.Errorf("auth: login mfa: %w", err)
		}
		if ch.Attempts+1 >= domain.MFAMaxChallengeAttempts {
			if _, err := s.d.MFA.ConsumeMFAChallenge(ctx, u.ID, hash); err != nil {
				return AuthResult{}, fmt.Errorf("auth: login mfa: %w", err)
			}
		}
		return AuthResult{}, domain.ErrInvalidMFACode
	}
	if err := s.requireVerified(ctx, u, false); err != nil {
		return AuthResult{}, err
	}
	consumed, err := s.d.MFA.ConsumeMFAChallenge(ctx, u.ID, hash)
	if err != nil {
		return AuthResult{}, fmt.Errorf("auth: login mfa: %w", err)
	}
	if !consumed {
		return AuthResult{}, domain.ErrInvalidMFAToken
	}
	if err := s.auditAdminLogin(ctx, u); err != nil {
		return AuthResult{}, err
	}
	tokens, err := s.issueSession(ctx, u, "", true)
	if err != nil {
		return AuthResult{}, err
	}
	return AuthResult{User: u, Tokens: tokens}, nil
}

// activeAccount lee la cuenta de la sesión; una que ya no existe o está dada de
// baja es ErrInvalidSession.
func (s *Service) activeAccount(ctx context.Context, userID string) (domain.User, error) {
	u, err := s.d.Users.ByID(ctx, userID)
	if err != nil {
		if domain.Is(err, domain.ErrUserNotFound) {
			return domain.User{}, domain.ErrInvalidSession
		}
		return domain.User{}, fmt.Errorf("auth: mfa: %w", err)
	}
	if !u.IsActive() {
		return domain.User{}, domain.ErrInvalidSession
	}
	return u, nil
}

// EnrollMFA inicia el enrolamiento TOTP (RF-01): exige la contraseña (una
// sesión robada no basta para poner un factor ajeno), genera el secreto, lo
// guarda cifrado como pendiente y devuelve la URI otpauth una sola vez. El
// factor no cuenta hasta confirmarlo con un primer código.
func (s *Service) EnrollMFA(ctx context.Context, userID, password string) (MFAEnrollment, error) {
	if err := s.mfaReady(); err != nil {
		return MFAEnrollment{}, err
	}
	u, err := s.activeAccount(ctx, userID)
	if err != nil {
		return MFAEnrollment{}, err
	}
	if u.MFA.Enabled() {
		return MFAEnrollment{}, domain.ErrMFAAlreadyEnabled
	}
	if !s.mfaAllow(ctx, u.ID) {
		return MFAEnrollment{}, ErrMFATooManyAttempts
	}
	ok, err := s.checkPassword(ctx, &u, password)
	if err != nil {
		return MFAEnrollment{}, fmt.Errorf("auth: mfa: %w", err)
	}
	if !ok {
		s.event(ctx, "mfa.failed", "denied", "medium", "user:"+u.ID)
		return MFAEnrollment{}, domain.ErrWrongPassword
	}
	secret, err := domain.GenerateTOTPSecret()
	if err != nil {
		return MFAEnrollment{}, err
	}
	enc, err := s.d.Cipher.Encrypt(secret, u.ID)
	if err != nil {
		return MFAEnrollment{}, fmt.Errorf("auth: cifrar secreto de MFA: %w", err)
	}
	stored, err := s.d.MFA.SetPendingMFA(ctx, u.ID, enc, s.now())
	if err != nil {
		return MFAEnrollment{}, fmt.Errorf("auth: mfa: %w", err)
	}
	if !stored {
		return MFAEnrollment{}, domain.ErrMFAAlreadyEnabled
	}
	s.event(ctx, "mfa.enroll_started", "success", "info", "user:"+u.ID)
	return MFAEnrollment{OTPAuthURI: domain.TOTPURI(u.Email, secret), ExpiresIn: domain.MFAPendingTTL}, nil
}

// ConfirmMFA activa el factor con el primer código válido y devuelve los
// códigos de recuperación, que se muestran una sola vez (RF-01, RF-04).
func (s *Service) ConfirmMFA(ctx context.Context, userID, code string) ([]string, error) {
	if err := s.mfaReady(); err != nil {
		return nil, err
	}
	u, err := s.activeAccount(ctx, userID)
	if err != nil {
		return nil, err
	}
	if u.MFA.Enabled() {
		return nil, domain.ErrMFAAlreadyEnabled
	}
	now := s.now()
	if !u.MFA.PendingValid(now) {
		return nil, domain.ErrMFANoPending
	}
	if !s.mfaAllow(ctx, u.ID) {
		return nil, ErrMFATooManyAttempts
	}
	secret, err := s.d.Cipher.Decrypt(u.MFA.Pending, u.ID)
	if err != nil {
		return nil, fmt.Errorf("auth: descifrar secreto de MFA: %w", err)
	}
	step, ok := domain.MatchTOTP(secret, strings.TrimSpace(code), now)
	if !ok {
		s.event(ctx, "mfa.failed", "denied", "medium", "user:"+u.ID)
		return nil, domain.ErrInvalidMFACode
	}
	codes, err := domain.GenerateRecoveryCodes()
	if err != nil {
		return nil, err
	}
	hashes := make([]string, len(codes))
	for i, c := range codes {
		hashes[i] = domain.HashRecoveryCode(c)
	}
	activated, err := s.d.MFA.ActivateMFA(ctx, u.ID, u.MFA.Pending, step, hashes, now)
	if err != nil {
		return nil, fmt.Errorf("auth: activar mfa: %w", err)
	}
	if !activated {
		return nil, domain.ErrMFANoPending
	}
	s.event(ctx, "mfa.enrolled", "success", "info", "user:"+u.ID)
	return codes, nil
}

// DisableMFA desactiva el factor (RF-07) con contraseña y un código TOTP o de
// recuperación. Una cuenta admin no puede si la MFA de administración es
// obligatoria.
func (s *Service) DisableMFA(ctx context.Context, userID, password, code string) error {
	if err := s.mfaReady(); err != nil {
		return err
	}
	u, err := s.activeAccount(ctx, userID)
	if err != nil {
		return err
	}
	if !u.MFA.Enabled() {
		return domain.ErrMFANotEnabled
	}
	if u.Role == domain.RoleAdmin && s.d.AdminMFARequired {
		return domain.ErrMFADisableForbidden
	}
	if !s.mfaAllow(ctx, u.ID) {
		return ErrMFATooManyAttempts
	}
	ok, err := s.checkPassword(ctx, &u, password)
	if err != nil {
		return fmt.Errorf("auth: mfa: %w", err)
	}
	if !ok {
		s.event(ctx, "mfa.failed", "denied", "medium", "user:"+u.ID)
		return domain.ErrWrongPassword
	}
	_, valid, err := s.verifyFactor(ctx, u, strings.TrimSpace(code))
	if err != nil {
		return err
	}
	if !valid {
		return domain.ErrInvalidMFACode
	}
	if _, err := s.d.MFA.DisableMFA(ctx, u.ID, s.now()); err != nil {
		return fmt.Errorf("auth: desactivar mfa: %w", err)
	}
	s.event(ctx, "mfa.disabled", "success", "medium", "user:"+u.ID)
	return nil
}
