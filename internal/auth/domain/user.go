// Package domain contiene la entidad User y las reglas de la cuenta (spec 003).
// Solo importa la biblioteca estándar y los errores de dominio compartidos
// (Art. III).
package domain

import (
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
	images "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/domain"
)

// Role es el rol de una cuenta (RF-10).
type Role string

// Roles válidos.
const (
	RoleUser  Role = "user"
	RoleAdmin Role = "admin"
)

// Status es el estado de una cuenta.
type Status string

// Estados de una cuenta. Una cuenta dada de baja no inicia sesión (RF-08).
const (
	StatusActive      Status = "active"
	StatusDeactivated Status = "deactivated"
)

// DeletedDisplayName es el nombre que muestra una cuenta dada de baja (RF-09).
const DeletedDisplayName = "Cuenta eliminada"

// Límites de los campos (RF-03, RF-08).
const (
	MaxEmailLen       = 254
	MinPasswordLen    = 8
	MaxPasswordLen    = 72
	MinDisplayNameLen = 2
	MaxDisplayNameLen = 40
	// MaxBioLen y MaxBioLines limitan la biografía (spec 025, RF-05, C-2).
	MaxBioLen   = 160
	MaxBioLines = 3
)

// User es una cuenta de VAIVÉN. Una misma cuenta puede publicar y solicitar.
type User struct {
	ID              string
	Email           string // normalizado; anonimizado tras la baja
	PasswordHash    string // argon2id en formato PHC; nunca sale del backend
	DisplayName     string
	Phone           *string
	Role            Role
	Status          Status
	AcceptedTermsAt time.Time
	RatingSum       int64
	RatingCount     int64
	SuspendedUntil  *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
	Version         int64
	DeactivatedAt   *time.Time
	EmailVerifiedAt *time.Time
	// CredentialGeneration increments on password reset. Existing accounts start at zero.
	CredentialGeneration int64
	// MFA es el segundo factor TOTP (spec 019); el valor cero es «sin factor».
	MFA MFA
	// Avatar es la foto de perfil verificada (spec 025); nil sin foto.
	Avatar *images.Image
	// Bio es la biografía corta (spec 025); nil sin biografía.
	Bio *string
}

// IsActive indica si la cuenta puede iniciar sesión.
func (u User) IsActive() bool { return u.Status == StatusActive }

// IsSuspended indica si la cuenta está suspendida en el instante now (RF-13).
func (u User) IsSuspended(now time.Time) bool {
	return u.SuspendedUntil != nil && now.Before(*u.SuspendedUntil)
}

// RatingAverage es el promedio de calificaciones, o nil si no tiene (RF-09).
func (u User) RatingAverage() *float64 {
	if u.RatingCount <= 0 {
		return nil
	}
	avg := float64(u.RatingSum) / float64(u.RatingCount)
	return &avg
}

// PublicUser es el perfil que ve cualquier persona autenticada (RF-09). Nunca
// lleva correo ni teléfono (Art. VI.4).
type PublicUser struct {
	ID            string
	DisplayName   string
	RatingAverage *float64
	RatingCount   int64
	MemberSince   time.Time
	Avatar        *images.Image // spec 025; nil sin foto o tras la baja
	Bio           *string       // spec 025; nil sin biografía o tras la baja
}

// Public devuelve el perfil público; una cuenta dada de baja se muestra como
// «Cuenta eliminada».
func (u User) Public() PublicUser {
	if !u.IsActive() {
		// Una cuenta eliminada no muestra promedio aunque un documento
		// anterior a la baja limpia aún conserve las sumas (spec 021, N-2).
		return PublicUser{ID: u.ID, DisplayName: DeletedDisplayName, MemberSince: u.CreatedAt}
	}
	return PublicUser{
		ID:            u.ID,
		DisplayName:   u.DisplayName,
		RatingAverage: u.RatingAverage(),
		RatingCount:   u.RatingCount,
		MemberSince:   u.CreatedAt,
		Avatar:        u.Avatar,
		Bio:           u.Bio,
	}
}

// NormalizeEmail quita espacios y pasa a minúsculas (RF-02).
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// NormalizeDisplayName quita espacios al inicio y al final.
func NormalizeDisplayName(name string) string {
	return strings.TrimSpace(name)
}

// AnonymizedEmail es el correo que reemplaza al original tras la baja: único,
// no enrutable (dominio .invalid, RFC 2606) y sin datos de la persona. Libera
// el correo original para una cuenta nueva.
func AnonymizedEmail(userID string) string {
	return "deleted+" + userID + "@vaiven.invalid"
}

var phonePattern = regexp.MustCompile(`^\+?[0-9]{10,15}$`)

// ValidateEmail revisa un correo ya normalizado.
func ValidateEmail(email string) []shared.Detail {
	if email == "" {
		return []shared.Detail{{Field: "email", Issue: "es obligatorio"}}
	}
	if len(email) > MaxEmailLen {
		return []shared.Detail{{Field: "email", Issue: "es demasiado largo"}}
	}
	a, err := mail.ParseAddress(email)
	if err != nil || a.Address != email || !strings.Contains(email[strings.LastIndex(email, "@"):], ".") {
		return []shared.Detail{{Field: "email", Issue: "formato inválido"}}
	}
	return nil
}

// ValidatePassword exige de 8 a 72 caracteres (RF-03).
func ValidatePassword(password string) []shared.Detail {
	n := utf8.RuneCountInString(password)
	if n < MinPasswordLen || n > MaxPasswordLen {
		return []shared.Detail{{Field: "password", Issue: "debe tener de 8 a 72 caracteres"}}
	}
	return nil
}

// ValidateDisplayName exige de 2 a 40 caracteres (RF-08), ya sin espacios en
// los extremos.
func ValidateDisplayName(name string) []shared.Detail {
	n := utf8.RuneCountInString(name)
	if n < MinDisplayNameLen || n > MaxDisplayNameLen {
		return []shared.Detail{{Field: "displayName", Issue: "debe tener de 2 a 40 caracteres"}}
	}
	return nil
}

// ValidatePhone acepta de 10 a 15 dígitos con «+» opcional.
func ValidatePhone(phone string) []shared.Detail {
	if !phonePattern.MatchString(phone) {
		return []shared.Detail{{Field: "phone", Issue: "debe tener de 10 a 15 dígitos"}}
	}
	return nil
}

// NormalizeBio quita espacios en los extremos y unifica los saltos de línea
// en LF (spec 025). Una biografía vacía tras normalizar significa «quitarla».
func NormalizeBio(bio string) string {
	bio = strings.ReplaceAll(bio, "\r\n", "\n")
	return strings.TrimSpace(bio)
}

// ValidateBio revisa una biografía ya normalizada y no vacía: de 1 a 160
// caracteres, hasta 3 líneas y sin caracteres de control salvo el salto de
// línea (spec 025, RF-05, C-2).
func ValidateBio(bio string) []shared.Detail {
	n := utf8.RuneCountInString(bio)
	switch {
	case !utf8.ValidString(bio):
		return []shared.Detail{{Field: "bio", Issue: "texto inválido"}}
	case n < 1 || n > MaxBioLen:
		return []shared.Detail{{Field: "bio", Issue: "debe tener de 1 a 160 caracteres"}}
	case strings.Count(bio, "\n") > MaxBioLines-1:
		return []shared.Detail{{Field: "bio", Issue: "debe tener como máximo 3 líneas"}}
	}
	for _, r := range bio {
		if r != '\n' && (unicode.IsControl(r) || r == '\u2028' || r == '\u2029') {
			return []shared.Detail{{Field: "bio", Issue: "tiene caracteres no permitidos"}}
		}
	}
	return nil
}
