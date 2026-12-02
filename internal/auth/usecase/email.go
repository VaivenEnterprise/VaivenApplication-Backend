package usecase

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
)

var (
	// ErrInvalidEmailCode is uniform across all failures to verify a supplied code.
	ErrInvalidEmailCode = shared.NewValidation("El código no es válido o venció.")
	// ErrEmailUnavailable reports temporary or configured unavailability.
	ErrEmailUnavailable = shared.NewUnavailable("El servicio de correo no está disponible por ahora.")
)

// EmailDeps configures transactional account email.
type EmailDeps struct {
	Challenges EmailChallenges
	Accounts   EmailAccounts
	Refresh    RefreshTokens
	Hasher     PasswordHasher
	Tx         TxRunner
	Sender     EmailSender
	Secret     string
	Now        func() time.Time
	// LinkBaseURL es la URL pública de la API para el enlace del correo de
	// verificación (spec 026, RF-05); vacía = el correo lleva solo el código.
	LinkBaseURL string
}

// EmailService handles verification and recovery independently of login and registration.
type EmailService struct {
	d   EmailDeps
	key []byte
	box cipher.AEAD
}

// NewEmailService creates the account email service. The API only calls it when enabled.
func NewEmailService(d EmailDeps) (*EmailService, error) {
	if d.Challenges == nil || d.Accounts == nil || d.Refresh == nil || d.Hasher == nil ||
		d.Tx == nil || d.Sender == nil || len(d.Secret) < 32 {
		return nil, errors.New("auth email: faltan dependencias del servicio")
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	key := []byte(d.Secret)
	box, err := aes.NewCipher(emailMAC(key, "recipient-key"))
	if err != nil {
		return nil, fmt.Errorf("auth email: cifrado: %w", err)
	}
	recipientCipher, err := cipher.NewGCM(box)
	if err != nil {
		return nil, fmt.Errorf("auth email: cifrado: %w", err)
	}
	d.Secret = ""
	return &EmailService{d: d, key: key, box: recipientCipher}, nil
}

func emailMAC(key []byte, parts ...string) []byte {
	mac := hmac.New(sha256.New, key)
	for _, part := range parts {
		// Length-prefix every component so namespaces and inputs cannot overlap.
		_, _ = mac.Write(binary.BigEndian.AppendUint64(nil, uint64(len(part))))
		_, _ = mac.Write([]byte(part))
	}
	return mac.Sum(nil)
}

func emailKey(key []byte, purpose domain.EmailPurpose, target string) string {
	return hex.EncodeToString(emailMAC(key, "challenge-key", string(purpose), target))
}

// RateKey returns a pseudonymous key shared by replicas for per-identity limits.
func (s *EmailService) RateKey(purpose domain.EmailPurpose, target string) string {
	if purpose == domain.PurposePasswordReset {
		target = domain.NormalizeEmail(target)
	}
	return hex.EncodeToString(emailMAC(s.key, "rate-key", string(purpose), target))
}

func (s *EmailService) now() time.Time {
	return s.d.Now().UTC().Truncate(time.Millisecond)
}

// RequestVerification queues a code for the authenticated account.
func (s *EmailService) RequestVerification(ctx context.Context, userID string) error {
	if userID == "" {
		return domain.ErrInvalidSession
	}
	return s.enqueue(ctx, domain.PurposeEmailVerification, userID)
}

// RequestPasswordReset stores the request before resolving the address in the worker.
func (s *EmailService) RequestPasswordReset(ctx context.Context, email string) error {
	email = domain.NormalizeEmail(email)
	if details := domain.ValidateEmail(email); len(details) != 0 {
		return shared.NewValidation("Revisa los datos marcados.", details...)
	}
	return s.enqueue(ctx, domain.PurposePasswordReset, email)
}

func (s *EmailService) enqueue(ctx context.Context, purpose domain.EmailPurpose, target string) error {
	nonce, err := randomID()
	if err != nil {
		return ErrEmailUnavailable.Wrap(err)
	}
	now := s.now()
	ch := EmailChallenge{
		Key: emailKey(s.key, purpose, target), Nonce: nonce, Purpose: purpose,
		CreatedAt: now, DueAt: now, ExpiresAt: now.Add(domain.EmailCodeTTL),
	}
	if purpose == domain.PurposePasswordReset {
		iv := make([]byte, s.box.NonceSize())
		if _, err := rand.Read(iv); err != nil {
			return ErrEmailUnavailable.Wrap(err)
		}
		ch.Recipient = s.box.Seal(iv, iv, []byte(target), emailAAD(ch))
	} else {
		ch.UserID = target
	}
	if err := s.d.Challenges.Enqueue(ctx, ch); err != nil {
		return ErrEmailUnavailable.Wrap(err)
	}
	return nil
}

func emailAAD(ch EmailChallenge) []byte {
	return []byte(ch.Key + "." + ch.Nonce)
}

// ConfirmVerification confirms the current address for the authenticated account.
func (s *EmailService) ConfirmVerification(ctx context.Context, userID, code string) error {
	if userID == "" {
		return domain.ErrInvalidSession
	}
	ch, err := s.checkCode(ctx, domain.PurposeEmailVerification, userID, code)
	if err != nil {
		return err
	}
	return s.confirm(ctx, ch, "")
}

// ConfirmPasswordReset changes the existing password and invalidates older sessions.
func (s *EmailService) ConfirmPasswordReset(ctx context.Context, email, code, password string) error {
	email = domain.NormalizeEmail(email)
	if details := domain.ValidateEmail(email); len(details) != 0 {
		return shared.NewValidation("Revisa los datos marcados.", details...)
	}
	if details := domain.ValidatePassword(password); len(details) != 0 {
		details[0].Field = "newPassword"
		return shared.NewValidation("Revisa los datos marcados.", details...)
	}
	ch, err := s.checkCode(ctx, domain.PurposePasswordReset, email, code)
	if err != nil {
		return err
	}
	hash, err := s.d.Hasher.Hash(ctx, password)
	if err != nil {
		return ErrEmailUnavailable.Wrap(err)
	}
	return s.confirm(ctx, ch, hash)
}

func (s *EmailService) checkCode(ctx context.Context, purpose domain.EmailPurpose, target, code string) (EmailChallenge, error) {
	if !domain.ValidEmailCode(code) {
		return EmailChallenge{}, ErrInvalidEmailCode
	}
	key := emailKey(s.key, purpose, target)
	now := s.now()
	ch, ok, err := s.d.Challenges.Find(ctx, key, now)
	if err != nil {
		return EmailChallenge{}, ErrEmailUnavailable.Wrap(err)
	}
	if !ok || ch.Purpose != purpose {
		return EmailChallenge{}, ErrInvalidEmailCode
	}
	if !hmac.Equal(ch.CodeDigest, s.codeDigest(ch, code)) {
		if err := s.d.Challenges.CountFailure(ctx, key, ch.Nonce, now); err != nil {
			return EmailChallenge{}, ErrEmailUnavailable.Wrap(err)
		}
		return EmailChallenge{}, ErrInvalidEmailCode
	}
	return ch, nil
}

func (s *EmailService) codeDigest(ch EmailChallenge, code string) []byte {
	return emailMAC(s.key, "challenge-code", ch.Key, ch.Nonce, code)
}

func (s *EmailService) confirm(ctx context.Context, ch EmailChallenge, hash string) error {
	err := s.d.Tx.Do(ctx, func(tx context.Context) error {
		now := s.now()
		ok, err := s.d.Challenges.Consume(tx, ch.Key, ch.Nonce, now)
		if err != nil {
			return err
		}
		if !ok {
			return ErrInvalidEmailCode
		}
		u, err := s.d.Accounts.ByID(tx, ch.UserID)
		if domain.Is(err, domain.ErrUserNotFound) {
			return ErrInvalidEmailCode
		}
		if err != nil {
			return err
		}
		if !u.EmailEligible(ch.Purpose) || !hmac.Equal(ch.EmailBinding, s.emailBinding(u)) {
			return ErrInvalidEmailCode
		}
		if ch.Purpose == domain.PurposeEmailVerification {
			ok, err = s.d.Accounts.VerifyEmail(tx, u.ID, u.Email, now)
		} else {
			ok, err = s.d.Accounts.ResetPassword(tx, u.ID, u.Email, hash, ch.CredentialGeneration, now)
		}
		if err != nil {
			return err
		}
		if !ok {
			return ErrInvalidEmailCode
		}
		if ch.Purpose == domain.PurposePasswordReset {
			// Recibir el código prueba que la persona controla el correo (spec
			// 026, RF-11): queda verificado.
			if !u.EmailVerified() {
				if _, err := s.d.Accounts.VerifyEmail(tx, u.ID, u.Email, now); err != nil {
					return err
				}
			}
			return s.d.Refresh.DeleteAllForUser(tx, u.ID)
		}
		return nil
	})
	if err != nil && !domain.Is(err, ErrInvalidEmailCode) {
		return ErrEmailUnavailable.Wrap(err)
	}
	return err
}

func (s *EmailService) emailBinding(u domain.User) []byte {
	return emailMAC(s.key, "account-email", u.ID, u.Email)
}

// EmailErasure deletes pending and issued auth email work during account erasure.
type EmailErasure func(ctx context.Context, userID, email string) error

// NewEmailErasure remains usable with sending disabled. With no key, the
// already-associated records can still be deleted by user ID.
func NewEmailErasure(challenges EmailChallenges, secret string) EmailErasure {
	return func(ctx context.Context, userID, email string) error {
		var resetKey string
		if secret != "" {
			resetKey = emailKey([]byte(secret), domain.PurposePasswordReset, email)
		}
		return challenges.DeleteForUser(ctx, userID, resetKey)
	}
}

// linkPath es la ruta del enlace «Verificar mi correo» (api/paths/auth.yaml).
const linkPath = "/api/v1/auth/email-verification/link?t="

// linkToken firma el desafío para el enlace (spec 026, RF-06):
// <userId>.<nonce>.<hmac>. El id y el nonce no son secretos; la firma con
// EMAIL_CHALLENGE_SECRET impide fabricar o alterar el enlace, y el nonce lo
// ata a un solo envío. La clave de búsqueda no viaja en el enlace: el servidor
// la recalcula con HMAC (VerifyLink), así ningún dato de la URL llega tal cual
// a la consulta.
func (s *EmailService) linkToken(ch EmailChallenge) string {
	return ch.UserID + "." + ch.Nonce + "." + hex.EncodeToString(emailMAC(s.key, "verify-link", ch.UserID, ch.Nonce))
}

// verifyLink es la URL del botón del correo; vacía si no aplica.
func (s *EmailService) verifyLink(ch EmailChallenge) string {
	if ch.Purpose != domain.PurposeEmailVerification || s.d.LinkBaseURL == "" {
		return ""
	}
	return s.d.LinkBaseURL + linkPath + s.linkToken(ch)
}

// maxLinkToken acota el token que se acepta del enlace.
const maxLinkToken = 256

// VerifyLink verifica el correo con el token del enlace (spec 026, RF-07). Un
// token alterado, vencido, ya usado o de un envío anterior da
// ErrInvalidEmailCode, sin decir cuál de esos casos fue.
func (s *EmailService) VerifyLink(ctx context.Context, token string) error {
	if len(token) == 0 || len(token) > maxLinkToken {
		return ErrInvalidEmailCode
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return ErrInvalidEmailCode
	}
	userID, nonce := parts[0], parts[1]
	sig, err := hex.DecodeString(parts[2])
	if err != nil || !hmac.Equal(sig, emailMAC(s.key, "verify-link", userID, nonce)) {
		return ErrInvalidEmailCode
	}
	// La clave es un HMAC calculado por el servidor, igual que al encolar.
	ch, ok, err := s.d.Challenges.Find(ctx, emailKey(s.key, domain.PurposeEmailVerification, userID), s.now())
	if err != nil {
		return ErrEmailUnavailable.Wrap(err)
	}
	if !ok || ch.Purpose != domain.PurposeEmailVerification || ch.Nonce != nonce {
		return ErrInvalidEmailCode
	}
	return s.confirm(ctx, ch, "")
}

// ResendVerification encola otro correo de verificación sin sesión (spec 026,
// RF-08) si existe una cuenta activa sin verificar con ese correo. No revela
// nada: el resultado es el mismo exista o no la cuenta (RNF-01).
func (s *EmailService) ResendVerification(ctx context.Context, email string) error {
	email = domain.NormalizeEmail(email)
	if details := domain.ValidateEmail(email); len(details) != 0 {
		return shared.NewValidation("Revisa los datos marcados.", details...)
	}
	u, err := s.d.Accounts.ByEmail(ctx, email)
	if domain.Is(err, domain.ErrUserNotFound) {
		return nil
	}
	if err != nil {
		return ErrEmailUnavailable.Wrap(err)
	}
	if !u.EmailEligible(domain.PurposeEmailVerification) {
		return nil
	}
	return s.enqueue(ctx, domain.PurposeEmailVerification, u.ID)
}
