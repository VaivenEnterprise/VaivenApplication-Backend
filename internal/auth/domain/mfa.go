package domain

import (
	"time"

	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
)

// Tiempos y límites del segundo factor (spec 019).
const (
	// MFAPendingTTL es lo que dura un enrolamiento sin confirmar.
	MFAPendingTTL = 10 * time.Minute
	// MFAChallengeTTL es la vida del mfaToken del segundo paso del login.
	MFAChallengeTTL = 5 * time.Minute
	// MFAMaxChallengeAttempts son los códigos erróneos que consumen un mfaToken.
	MFAMaxChallengeAttempts = 5
	// MFAMaxChallenges es cuántos mfaToken simultáneos guarda una cuenta.
	MFAMaxChallenges = 3
)

// MFAChallenge es el mfaToken emitido tras la contraseña correcta: de un solo
// uso y de vida corta. Solo se guarda su hash.
type MFAChallenge struct {
	Hash      string
	ExpiresAt time.Time
	Attempts  int
}

// MFA es el estado del segundo factor TOTP de una cuenta. Los secretos van
// cifrados (AES-GCM) y nunca salen del backend.
type MFA struct {
	// Secret es el secreto TOTP cifrado de un factor activo.
	Secret string
	// Pending es el secreto cifrado de un enrolamiento sin confirmar.
	Pending   string
	PendingAt *time.Time
	EnabledAt *time.Time
	// LastStep es el último paso TOTP aceptado (anti-replay, RF-03).
	LastStep int64
	// RecoveryRemaining son los códigos de recuperación sin usar.
	RecoveryRemaining int
	Challenges        []MFAChallenge
}

// Enabled indica si el factor está activo.
func (m MFA) Enabled() bool { return m.EnabledAt != nil && m.Secret != "" }

// PendingValid indica si hay un enrolamiento vigente en el instante now.
func (m MFA) PendingValid(now time.Time) bool {
	return m.Pending != "" && m.PendingAt != nil && now.Before(m.PendingAt.Add(MFAPendingTTL))
}

// Errores del segundo factor. Se reutilizan los códigos permitidos por el
// Art. IV.3 (no hay código nuevo); el motivo viaja en details (spec 019, §9).
var (
	// ErrInvalidMFAToken: el mfaToken no existe, venció o ya se usó.
	ErrInvalidMFAToken = shared.NewUnauthorized("Tu verificación venció. Inicia sesión de nuevo.")
	// ErrInvalidMFACode: el código no es correcto.
	ErrInvalidMFACode = shared.NewUnauthorized("El código no es correcto.")
	// ErrMFAAlreadyEnabled: la cuenta ya tiene el factor activo.
	ErrMFAAlreadyEnabled = shared.NewConflict("Ya tienes la verificación en dos pasos activada.")
	// ErrMFANotEnabled: la cuenta no tiene el factor activo.
	ErrMFANotEnabled = shared.NewConflict("No tienes la verificación en dos pasos activada.")
	// ErrMFANoPending: no hay un enrolamiento vigente que confirmar.
	ErrMFANoPending = shared.NewConflict("No hay una activación en curso. Vuelve a comenzar.")
	// ErrMFADisableForbidden: un administrador no puede desactivar el factor.
	ErrMFADisableForbidden = shared.NewForbidden("Una cuenta de administración no puede desactivar la verificación en dos pasos.")
	// ErrMFAUnavailable: el servicio no está configurado en este entorno.
	ErrMFAUnavailable = shared.NewUnavailable("La verificación en dos pasos no está disponible por ahora.")
)

// NewMFARequired es el 403 `forbidden` de las rutas de administración sin
// segundo factor en la sesión (spec 019). enroll indica que la cuenta aún no
// tiene el factor activo y debe enrolarlo; si no, debe iniciar sesión con el
// código. El motivo va en details: field «mfa», issue «enrollment_required» o
// «required».
func NewMFARequired(enroll bool) *shared.Error {
	issue := "required"
	msg := "Verifica tu identidad con el código de tu app autenticadora para usar esta función. Inicia sesión de nuevo."
	if enroll {
		issue = "enrollment_required"
		msg = "Activa la verificación en dos pasos para usar las funciones de administración."
	}
	e := shared.NewForbidden(msg)
	e.Details = []shared.Detail{{Field: "mfa", Issue: issue}}
	return e
}
