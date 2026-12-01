package security

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// MinSecretLen es la longitud mínima del secreto de JWT (plan P-02).
const MinSecretLen = 32

// ErrInvalidToken indica un token de acceso ausente, mal formado, con firma o
// algoritmo incorrectos o vencido. No distingue el motivo a propósito.
var ErrInvalidToken = errors.New("security: token de acceso inválido")

// Issuer y Audience identifican los tokens de VAIVÉN (spec 018, C-11): un
// token sin ellos, o con otros valores, se rechaza aunque la firma sea válida.
const (
	Issuer   = "vaiven-api"
	Audience = "vaiven-mobile"
)

// AccessClaims es la identidad que lleva un token de acceso válido.
type AccessClaims struct {
	UserID    string
	Role      string
	ExpiresAt time.Time
	// TokenID (jti), SessionID (sid: familia de refresh) e IssuedAt (iat)
	// sirven para revocar el token antes de que venza (spec 018, C-12).
	TokenID   string
	SessionID string
	IssuedAt  time.Time
	// CredentialGeneration identifies which password the session authenticated with.
	CredentialGeneration int64
	// AMR son los métodos con los que se autenticó la sesión (RFC 8176): «pwd»
	// y, tras el segundo factor, «otp» (spec 019). Un token anterior a la 019
	// no lo trae y cuenta como solo «pwd».
	AMR []string
}

// Métodos de autenticación del claim amr.
const (
	AMRPassword = "pwd"
	AMROTP      = "otp"
)

// HasAMR indica si la sesión se autenticó con el método dado.
func (c AccessClaims) HasAMR(method string) bool {
	for _, m := range c.AMR {
		if m == method {
			return true
		}
	}
	return false
}

type claims struct {
	Role                 string   `json:"role"`
	SessionID            string   `json:"sid,omitempty"`
	CredentialGeneration int64    `json:"cg,omitempty"`
	AMR                  []string `json:"amr,omitempty"`
	jwt.RegisteredClaims
}

// JWT emite y valida tokens de acceso HS256 (plan P-02) con los claims iss,
// aud, sub, role, sid, exp, iat y jti.
type JWT struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

// NewJWT crea el emisor. secret debe tener al menos MinSecretLen caracteres.
func NewJWT(secret string, ttl time.Duration) (*JWT, error) {
	if len(secret) < MinSecretLen {
		return nil, fmt.Errorf("security: el secreto de JWT debe tener al menos %d caracteres", MinSecretLen)
	}
	if ttl <= 0 {
		return nil, errors.New("security: la vida del token de acceso debe ser positiva")
	}
	return &JWT{secret: []byte(secret), ttl: ttl, now: time.Now}, nil
}

// TTL es la vida de los tokens de acceso.
func (j *JWT) TTL() time.Duration { return j.ttl }

// Issue firma un token de acceso para userID con su rol, sin sesión.
func (j *JWT) Issue(userID, role string) (string, error) {
	return j.IssueSession(userID, role, "")
}

// IssueSession firma un token de acceso ligado a la sesión (familia de
// refresh) sessionID, para poder revocarlo al cerrar esa sesión.
func (j *JWT) IssueSession(userID, role, sessionID string) (string, error) {
	return j.IssueSessionForGeneration(userID, role, sessionID, 0)
}

// IssueSessionForGeneration signs a session against a specific credential generation.
func (j *JWT) IssueSessionForGeneration(userID, role, sessionID string, generation int64) (string, error) {
	return j.IssueSessionAMR(userID, role, sessionID, generation, nil)
}

// IssueSessionAMR firma el token con los métodos de autenticación de la sesión
// (claim amr, spec 019). amr vacío equivale a ["pwd"].
func (j *JWT) IssueSessionAMR(userID, role, sessionID string, generation int64, amr []string) (string, error) {
	if len(amr) == 0 {
		amr = []string{AMRPassword}
	}
	jti := make([]byte, 16)
	if _, err := rand.Read(jti); err != nil {
		return "", fmt.Errorf("security: generar jti: %w", err)
	}
	now := j.now().UTC()
	c := claims{
		Role:                 role,
		SessionID:            sessionID,
		CredentialGeneration: generation,
		AMR:                  append([]string(nil), amr...),
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    Issuer,
			Audience:  jwt.ClaimStrings{Audience},
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(j.ttl)),
			ID:        hex.EncodeToString(jti),
		},
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(j.secret)
	if err != nil {
		return "", fmt.Errorf("security: firmar token: %w", err)
	}
	return s, nil
}

// Parse valida firma, algoritmo (solo HS256), emisor, audiencia y
// vencimiento, y devuelve la identidad. Cualquier problema devuelve
// ErrInvalidToken.
func (j *JWT) Parse(token string) (AccessClaims, error) {
	var c claims
	_, err := jwt.ParseWithClaims(token, &c,
		func(*jwt.Token) (any, error) { return j.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithIssuer(Issuer),
		jwt.WithAudience(Audience),
		jwt.WithTimeFunc(j.now),
	)
	if err != nil || c.Subject == "" || c.Role == "" || c.ID == "" || c.IssuedAt == nil || c.CredentialGeneration < 0 {
		return AccessClaims{}, ErrInvalidToken
	}
	return AccessClaims{
		UserID: c.Subject, Role: c.Role, ExpiresAt: c.ExpiresAt.Time,
		TokenID: c.ID, SessionID: c.SessionID, IssuedAt: c.IssuedAt.Time,
		CredentialGeneration: c.CredentialGeneration,
		AMR:                  c.AMR,
	}, nil
}
