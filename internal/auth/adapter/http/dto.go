package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
	images "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/domain"
)

// Peticiones (api/paths/auth.yaml). La frontera valida forma y tamaño con
// validator/v10 (Art. VI.2); las reglas de negocio las vuelve a validar el
// dominio.
type registerRequest struct {
	Email       string `json:"email" validate:"required,max=254"`
	Password    string `json:"password" validate:"required,max=72"`
	DisplayName string `json:"displayName" validate:"required,max=80"`
	AcceptTerms bool   `json:"acceptTerms"`
	IsAdult     bool   `json:"isAdult"`
}

type loginRequest struct {
	Email    string `json:"email" validate:"required,max=254"`
	Password string `json:"password" validate:"required,max=72"`
}

type loginMFARequest struct {
	MFAToken string `json:"mfaToken" validate:"required,max=128"`
	Code     string `json:"code" validate:"required,max=32"`
}

type mfaEnrollRequest struct {
	Password string `json:"password" validate:"required,max=72"`
}

type mfaConfirmRequest struct {
	Code string `json:"code" validate:"required,max=32"`
}

type mfaDisableRequest struct {
	Password string `json:"password" validate:"required,max=72"`
	Code     string `json:"code" validate:"required,max=32"`
}

type refreshRequest struct {
	RefreshToken string `json:"refreshToken" validate:"required,max=128"`
}

type deleteMeRequest struct {
	Password string `json:"password" validate:"required,max=72"`
}

type emailCodeRequest struct {
	Code string `json:"code"`
}

type passwordResetRequest struct {
	Email string `json:"email" validate:"required,max=254"`
}

type confirmPasswordResetRequest struct {
	Email       string `json:"email" validate:"required,max=254"`
	Code        string `json:"code"`
	NewPassword string `json:"newPassword" validate:"required,max=72"`
}

// updateMeRequest distingue un campo ausente (no cambia) de null (lo borra)
// en phone, avatar y bio (spec 025).
type updateMeRequest struct {
	DisplayName *string         `json:"displayName" validate:"omitempty,max=80"`
	Phone       json.RawMessage `json:"phone"`
	Avatar      json.RawMessage `json:"avatar"`
	Bio         json.RawMessage `json:"bio"`
}

// avatarInput es el ImageInput del contrato: solo el publicId.
type avatarInput struct {
	PublicID string `json:"publicId"`
}

// maxBioBytes acota la biografía en la frontera (160 caracteres de hasta 4
// bytes); la regla exacta la aplica el dominio.
const maxBioBytes = 640

// maxPublicIDLen es el máximo del contrato (ImageInput.publicId).
const maxPublicIDLen = 255

func (r updateMeRequest) changes() (usecase.ProfileChanges, error) {
	c := usecase.ProfileChanges{DisplayName: r.DisplayName}
	var details []shared.Detail
	phone, clearPhone, err := optionalString(r.Phone)
	if err != nil {
		details = append(details, shared.Detail{Field: "phone", Issue: "debe ser texto o null"})
	}
	c.Phone, c.ClearPhone = phone, clearPhone

	bio, clearBio, err := optionalString(r.Bio)
	switch {
	case err != nil:
		details = append(details, shared.Detail{Field: "bio", Issue: "debe ser texto o null"})
	case bio != nil && len(*bio) > maxBioBytes:
		details = append(details, shared.Detail{Field: "bio", Issue: "es demasiado largo"})
	}
	c.Bio, c.ClearBio = bio, clearBio

	switch raw := bytes.TrimSpace(r.Avatar); {
	case len(raw) == 0:
	case bytes.Equal(raw, []byte("null")):
		c.ClearAvatar = true
	default:
		var in avatarInput
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		switch err := dec.Decode(&in); {
		case err != nil:
			details = append(details, shared.Detail{Field: "avatar", Issue: "debe ser un objeto con publicId o null"})
		case in.PublicID == "":
			details = append(details, shared.Detail{Field: "avatar.publicId", Issue: "es obligatorio"})
		case len(in.PublicID) > maxPublicIDLen:
			details = append(details, shared.Detail{Field: "avatar.publicId", Issue: "es demasiado largo"})
		default:
			c.Avatar = &images.Ref{PublicID: in.PublicID}
		}
	}
	if len(details) > 0 {
		return c, shared.NewValidation(messageInvalidData, details...)
	}
	return c, nil
}

// optionalString lee un campo que puede faltar (nil, false), ser null
// (nil, true) o ser texto (&s, false).
func optionalString(raw json.RawMessage) (*string, bool, error) {
	raw = bytes.TrimSpace(raw)
	switch {
	case len(raw) == 0:
		return nil, false, nil
	case bytes.Equal(raw, []byte("null")):
		return nil, true, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, false, err
	}
	return &s, false, nil
}

// Respuestas (api/openapi.yaml: User, PublicUser, Tokens, AuthResult).
type userResponse struct {
	ID              string     `json:"id"`
	Email           string     `json:"email"`
	DisplayName     string     `json:"displayName"`
	Phone           *string    `json:"phone"`
	Role            string     `json:"role"`
	RatingAverage   *float64   `json:"ratingAverage"`
	RatingCount     int64      `json:"ratingCount"`
	CreatedAt       time.Time  `json:"createdAt"`
	EmailVerifiedAt *time.Time `json:"emailVerifiedAt,omitempty"`
	// MFAEnabled indica si la cuenta tiene el segundo factor activo (spec 019).
	MFAEnabled bool `json:"mfaEnabled"`
	// Avatar y Bio son el perfil de la spec 025; se omiten si no hay.
	Avatar *imageResponse `json:"avatar,omitempty"`
	Bio    *string        `json:"bio,omitempty"`
}

// imageResponse es el esquema Image del contrato (spec 004, RF-06 y RF-07).
type imageResponse struct {
	PublicID string `json:"publicId"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Format   string `json:"format"`
	Bytes    int64  `json:"bytes"`
	Delivery string `json:"delivery"`
	URL      string `json:"url"`
	ThumbURL string `json:"thumbUrl"`
}

// avatarURLs calcula las URL de la foto; false la omite de la respuesta.
type avatarURLs func(images.Image) (images.URLs, bool)

func toImageResponse(img *images.Image, urls avatarURLs) *imageResponse {
	if img == nil || urls == nil {
		return nil
	}
	u, ok := urls(*img)
	if !ok {
		return nil
	}
	return &imageResponse{
		PublicID: img.PublicID, Width: img.Width, Height: img.Height, Format: img.Format,
		Bytes: img.Bytes, Delivery: string(img.Delivery), URL: u.URL, ThumbURL: u.ThumbURL,
	}
}

func toUserResponse(u domain.User, urls avatarURLs) userResponse {
	return userResponse{
		ID:              u.ID,
		Email:           u.Email,
		DisplayName:     u.DisplayName,
		Phone:           u.Phone,
		Role:            string(u.Role),
		RatingAverage:   u.RatingAverage(),
		RatingCount:     u.RatingCount,
		CreatedAt:       u.CreatedAt.UTC(),
		EmailVerifiedAt: u.EmailVerifiedAt,
		MFAEnabled:      u.MFA.Enabled(),
		Avatar:          toImageResponse(u.Avatar, urls),
		Bio:             u.Bio,
	}
}

type publicUserResponse struct {
	ID            string    `json:"id"`
	DisplayName   string    `json:"displayName"`
	RatingAverage *float64  `json:"ratingAverage"`
	RatingCount   int64     `json:"ratingCount"`
	MemberSince   time.Time `json:"memberSince"`
	// Avatar y Bio (spec 025) se omiten si no hay o tras la baja.
	Avatar *imageResponse `json:"avatar,omitempty"`
	Bio    *string        `json:"bio,omitempty"`
}

func toPublicUserResponse(p domain.PublicUser, urls avatarURLs) publicUserResponse {
	return publicUserResponse{
		ID:            p.ID,
		DisplayName:   p.DisplayName,
		RatingAverage: p.RatingAverage,
		RatingCount:   p.RatingCount,
		MemberSince:   p.MemberSince.UTC(),
		Avatar:        toImageResponse(p.Avatar, urls),
		Bio:           p.Bio,
	}
}

type tokensResponse struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresIn    int64  `json:"expiresIn"`
}

func toTokensResponse(t usecase.Tokens) tokensResponse {
	return tokensResponse{
		AccessToken:  t.AccessToken,
		RefreshToken: t.RefreshToken,
		ExpiresIn:    int64(t.ExpiresIn / time.Second),
	}
}

type authResponse struct {
	User   userResponse   `json:"user"`
	Tokens tokensResponse `json:"tokens"`
}

// mfaChallengeResponse es la respuesta 200 de login cuando la cuenta tiene el
// segundo factor: sin usuario ni tokens de sesión (spec 019, RF-05).
type mfaChallengeResponse struct {
	MFARequired bool   `json:"mfaRequired"`
	MFAToken    string `json:"mfaToken"`
	ExpiresIn   int64  `json:"expiresIn"`
}

type mfaEnrollmentResponse struct {
	OTPAuthURI string `json:"otpauthUri"`
	ExpiresIn  int64  `json:"expiresIn"`
}

type mfaRecoveryCodesResponse struct {
	RecoveryCodes []string `json:"recoveryCodes"`
}

type refreshResponse struct {
	Tokens tokensResponse `json:"tokens"`
}

// messageInvalidData es el mensaje general de validation_failed.
const messageInvalidData = "Revisa los datos marcados."

// decoder lee y valida cuerpos JSON.
type decoder struct {
	v *validator.Validate
}

func newDecoder() decoder {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(func(f reflect.StructField) string { return jsonName(f.Tag.Get("json")) })
	return decoder{v: v}
}

// decode lee un único objeto JSON de body en dst y lo valida. Los errores son
// validation_failed con detalles por campo (nombres del JSON, en es-MX).
func (d decoder) decode(body io.Reader, dst any) error {
	dec := json.NewDecoder(body)
	if err := dec.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return shared.NewValidation("El cuerpo de la petición es demasiado grande.")
		}
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) && typeErr.Field != "" {
			return shared.NewValidation(messageInvalidData, shared.Detail{Field: typeErr.Field, Issue: "tipo de dato inválido"})
		}
		return shared.NewValidation("El cuerpo de la petición no es un JSON válido.")
	}
	if dec.More() {
		return shared.NewValidation("El cuerpo de la petición debe ser un solo objeto JSON.")
	}
	if err := d.v.Struct(dst); err != nil {
		var verrs validator.ValidationErrors
		if !errors.As(err, &verrs) {
			return shared.NewValidation(messageInvalidData)
		}
		details := make([]shared.Detail, 0, len(verrs))
		for _, fe := range verrs {
			details = append(details, shared.Detail{Field: fe.Field(), Issue: issueFor(fe.Tag())})
		}
		return shared.NewValidation(messageInvalidData, details...)
	}
	return nil
}

func issueFor(tag string) string {
	switch tag {
	case "required":
		return "es obligatorio"
	case "max":
		return "es demasiado largo"
	default:
		return "valor inválido"
	}
}

// jsonName devuelve el nombre del campo en el JSON a partir de su etiqueta.
func jsonName(tag string) string {
	name, _, _ := strings.Cut(tag, ",")
	if name == "-" {
		return ""
	}
	return name
}
