package usecase

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	imgport "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/port"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/moderation"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/usecase/ratelimit"
)

// Métodos de autenticación del claim amr (RFC 8176); coinciden con
// security.AMRPassword y security.AMROTP.
const (
	amrPassword = "pwd"
	amrOTP      = "otp"
)

// Tokens son las credenciales que recibe el cliente (plan §2).
type Tokens struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    time.Duration
}

// AuthResult es la respuesta de registro e inicio de sesión.
type AuthResult struct {
	User   domain.User
	Tokens Tokens
	// MFARequired indica que la contraseña fue correcta pero falta el segundo
	// factor: no hay tokens de sesión, solo MFAToken (spec 019, RF-05).
	MFARequired  bool
	MFAToken     string
	MFAExpiresIn time.Duration
	// VerificationRequired indica que la cuenta se creó pero debe verificar su
	// correo antes de entrar: no hay tokens (spec 026, RF-02).
	VerificationRequired bool
}

// Deps son las dependencias del Service.
type Deps struct {
	Users       Users
	Refresh     RefreshTokens
	Hasher      PasswordHasher
	Access      AccessTokens
	NewRefresh  RefreshGenerator
	HashRefresh RefreshHasher
	Bookings    ActiveBookingChecker // nil = NoActiveBookings
	RefreshTTL  time.Duration
	Now         func() time.Time // nil = time.Now
	NewFamilyID func() (string, error)
	Revocations Revocations    // nil = sin revocación inmediata
	Events      SecurityEvents // nil = sin eventos

	// Baja atómica (spec 021). Tx nil ejecuta la baja sin transacción (solo
	// pruebas y comandos sin replica set); la API siempre lo recibe. Erasers se
	// llaman en este orden dentro de la transacción.
	Tx      TxRunner
	Erasers []Eraser
	Jobs    Jobs             // nil = sin bandeja de salida (no se encolan fotos ni avisos)
	Pending PendingDeletions // nil = sin reanudación por marca
	// Images y Notices ejecutan los jobs de la bandeja (borrar una foto, avisar
	// a una contraparte). nil = ese tipo de job falla y se reintenta.
	Images       ImageDestroyer
	Notices      NoticeSender
	EmailErasure EmailErasure
	// Audit registra en la bitácora inmutable (spec 020): la baja de cuenta (en su
	// transacción, fallo cerrado), el inicio de sesión de administradores (fallo
	// cerrado) y la reutilización de un refresh token (mejor esfuerzo). Apagado
	// (valor cero) no audita.
	Audit audit.Guard

	// Segundo factor TOTP (spec 019). Con MFA o Cipher en nil el factor no está
	// disponible: las rutas responden 503 y una cuenta que ya lo tenga no inicia
	// sesión (falla cerrada).
	MFA    MFAStore
	Cipher SecretCipher
	// AdminMFARequired impide que una cuenta admin desactive el factor.
	AdminMFARequired bool
	// Límite de intentos de código por cuenta (Redis con respaldo local). Sin
	// Limiter no hay límite por cuenta (los hay por mfaToken y por IP).
	Limiter         ratelimit.Limiter
	LimiterFallback ratelimit.Limiter
	// MFAAttemptsPerAccount son los intentos de código por cuenta cada 15 min
	// (10 por defecto).
	MFAAttemptsPerAccount int

	// Perfil (spec 025). Avatars verifica la foto de perfil con Cloudinary y
	// calcula sus URL; nil = poner foto responde 503. Moderation revisa la
	// biografía; nil = moderation.AllowAll.
	Avatars    imgport.Service
	Moderation moderation.Checker

	// Verificación de correo obligatoria (spec 026). Con VerificationRequired,
	// Verifier es obligatorio: manda el correo al registrarse y al intentar
	// entrar sin verificar.
	VerificationRequired bool
	Verifier             Verifier
}

// Service implementa los casos de uso de la cuenta.
type Service struct {
	d       Deps
	resumer *Resumer
}

// NewService crea el servicio. Falla si falta una dependencia obligatoria.
func NewService(d Deps) (*Service, error) {
	if d.Users == nil || d.Refresh == nil || d.Hasher == nil || d.Access == nil ||
		d.NewRefresh == nil || d.HashRefresh == nil || d.RefreshTTL <= 0 {
		return nil, errors.New("auth: faltan dependencias del servicio")
	}
	if d.Bookings == nil {
		d.Bookings = NoActiveBookings{}
	}
	if d.Moderation == nil {
		d.Moderation = moderation.AllowAll{}
	}
	if d.VerificationRequired && d.Verifier == nil {
		return nil, errors.New("auth: la verificación obligatoria necesita el servicio de correo")
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Tx == nil {
		d.Tx = noTx{}
	}
	if d.NewFamilyID == nil {
		d.NewFamilyID = randomID
	}
	if d.MFAAttemptsPerAccount <= 0 {
		d.MFAAttemptsPerAccount = 10
	}
	// El señuelo lo calcula el Hasher al crearse (fuera de cualquier
	// petición); sin él no se puede igualar el tiempo del login.
	if d.Hasher.DecoyHash() == "" {
		return nil, errors.New("auth: el hasher no tiene hash señuelo")
	}
	resumer, err := NewResumer(ResumerDeps{
		Users: d.Users, Pending: d.Pending, Jobs: d.Jobs, Revocations: d.Revocations, AccessTTL: d.Access.TTL(),
		Images: d.Images, Notices: d.Notices, Events: d.Events, Now: d.Now,
	})
	if err != nil {
		return nil, err
	}
	return &Service{d: d, resumer: resumer}, nil
}

// ResumeDeletions hace una pasada de los pasos pendientes de las bajas: ejecuta
// los jobs vencidos y reanuda las cuentas marcadas con deletionPending (spec 021,
// RF-04). Es idempotente; la llama el worker de bajas.
func (s *Service) ResumeDeletions(ctx context.Context) (PassReport, error) {
	return s.resumer.ResumeDeletions(ctx)
}

// now devuelve la hora en UTC truncada a milisegundos (precisión de MongoDB).
func (s *Service) now() time.Time {
	return s.d.Now().UTC().Truncate(time.Millisecond)
}

// issueSession emite un token de acceso y un refresh token de la familia
// indicada (vacía = familia nueva, es decir, un inicio de sesión nuevo).
//
// mfa indica que la sesión pasó el segundo factor: el token lleva amr con
// «otp» y la familia de refresh lo hereda.
func (s *Service) issueSession(ctx context.Context, u domain.User, familyID string, mfa bool) (Tokens, error) {
	if familyID == "" {
		id, err := s.d.NewFamilyID()
		if err != nil {
			return Tokens{}, fmt.Errorf("auth: familia de sesión: %w", err)
		}
		familyID = id
	}
	amr := []string{amrPassword}
	if mfa {
		amr = append(amr, amrOTP)
	}
	access, err := s.d.Access.IssueSessionAMR(u.ID, string(u.Role), familyID, u.CredentialGeneration, amr)
	if err != nil {
		return Tokens{}, fmt.Errorf("auth: emitir token de acceso: %w", err)
	}
	refresh, hash, err := s.d.NewRefresh()
	if err != nil {
		return Tokens{}, fmt.Errorf("auth: emitir refresh token: %w", err)
	}
	now := s.now()
	if err := s.d.Refresh.Create(ctx, domain.RefreshToken{
		UserID:               u.ID,
		FamilyID:             familyID,
		TokenHash:            hash,
		ExpiresAt:            now.Add(s.d.RefreshTTL),
		CreatedAt:            now,
		CredentialGeneration: u.CredentialGeneration,
		MFA:                  mfa,
	}); err != nil {
		return Tokens{}, fmt.Errorf("auth: guardar refresh token: %w", err)
	}
	return Tokens{AccessToken: access, RefreshToken: refresh, ExpiresIn: s.d.Access.TTL()}, nil
}

// checkPassword verifica la contraseña de u. Si u es nil (el correo no
// existe) verifica contra el hash señuelo del Hasher: el mismo cálculo, el
// mismo turno y los mismos errores que con una cuenta real, y nunca coincide.
// Así el tiempo y la respuesta no revelan si el correo tiene cuenta (RF-04).
// El señuelo se calculó al arrancar, no depende del contexto de la petición, y
// una petición cancelada no deja ningún estado.
func (s *Service) checkPassword(ctx context.Context, u *domain.User, password string) (bool, error) {
	encoded := s.d.Hasher.DecoyHash()
	if u != nil {
		encoded = u.PasswordHash
	}
	ok, err := s.d.Hasher.Verify(ctx, password, encoded)
	if err != nil {
		return false, fmt.Errorf("auth: verificar contraseña: %w", err)
	}
	return ok && u != nil, nil
}

// randomID devuelve 16 bytes aleatorios en hexadecimal.
func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// event registra un evento de seguridad si hay quien lo reciba.
func (s *Service) event(ctx context.Context, name, result, severity, subject string) {
	if s.d.Events != nil {
		s.d.Events.Record(ctx, SecurityEvent{Name: name, Result: result, Severity: severity, Subject: subject})
	}
}

// revokeSessionAccess corta al instante los tokens de acceso de la sesión.
func (s *Service) revokeSessionAccess(ctx context.Context, familyID string) error {
	if s.d.Revocations == nil || familyID == "" {
		return nil
	}
	if err := s.d.Revocations.RevokeSession(ctx, familyID, s.d.Access.TTL()); err != nil {
		return fmt.Errorf("auth: revocar acceso de la sesión: %w", err)
	}
	return nil
}
