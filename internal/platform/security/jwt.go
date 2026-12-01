package security

import (
	"crypto/ecdsa"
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

// JWT emite y valida tokens de acceso (HS256, plan P-02, o ES256 con kid, spec
// 024 fase 4) con los claims iss, aud, sub, role, sid, exp, iat y jti.
type JWT struct {
	alg      string
	secret   []byte // firma HS256 y, con acceptHS, verificación de tokens HS256
	acceptHS bool
	signKey  *ecdsa.PrivateKey
	kid      string
	pubs     map[string]*ecdsa.PublicKey
	methods  []string
	ttl      time.Duration
	now      func() time.Time
}

// NewJWT crea el emisor. secret debe tener al menos MinSecretLen caracteres.
func NewJWT(secret string, ttl time.Duration) (*JWT, error) {
	if len(secret) < MinSecretLen {
		return nil, fmt.Errorf("security: el secreto de JWT debe tener al menos %d caracteres", MinSecretLen)
	}
	if ttl <= 0 {
		return nil, errors.New("security: la vida del token de acceso debe ser positiva")
	}
	return &JWT{alg: AlgHS256, secret: []byte(secret), acceptHS: true, methods: []string{AlgHS256}, ttl: ttl, now: time.Now}, nil
}

// NewJWTWithKeys crea el emisor según cfg: HS256 (igual que NewJWT) o ES256
// con kid, con claves públicas anteriores para rotar sin cortar sesiones.
func NewJWTWithKeys(cfg KeyConfig, ttl time.Duration) (*JWT, error) {
	if ttl <= 0 {
		return nil, errors.New("security: la vida del token de acceso debe ser positiva")
	}
	switch cfg.Alg {
	case "", AlgHS256:
		if cfg.SigningKey != "" {
			return nil, errors.New("security: hay clave de firma ES256 pero el algoritmo es HS256")
		}
		return NewJWT(cfg.HMACSecret, ttl)
	case AlgES256:
	default:
		return nil, fmt.Errorf("security: algoritmo JWT no soportado: %q", cfg.Alg)
	}
	if !ValidKID(cfg.SigningKID) {
		return nil, errors.New("security: ES256 exige un kid de firma válido (1 a 64 caracteres A-Z a-z 0-9 . _ -)")
	}
	key, err := ParseECPrivateKey(cfg.SigningKey)
	if err != nil {
		return nil, err
	}
	j := &JWT{
		alg: AlgES256, signKey: key, kid: cfg.SigningKID, ttl: ttl, now: time.Now,
		pubs:    map[string]*ecdsa.PublicKey{cfg.SigningKID: &key.PublicKey},
		methods: []string{AlgES256},
	}
	for _, vk := range cfg.VerifyKeys {
		if !ValidKID(vk.KID) {
			return nil, errors.New("security: kid inválido en las claves de verificación")
		}
		if _, dup := j.pubs[vk.KID]; dup {
			return nil, errors.New("security: kid repetido entre la clave de firma y las de verificación")
		}
		pub, err := ParseECPublicKey(vk.PublicPEM)
		if err != nil {
			return nil, fmt.Errorf("security: clave de verificación %q: %w", vk.KID, err)
		}
		j.pubs[vk.KID] = pub
	}
	if cfg.AcceptHS256 {
		if len(cfg.HMACSecret) < MinSecretLen {
			return nil, fmt.Errorf("security: el secreto HS256 de transición debe tener al menos %d caracteres", MinSecretLen)
		}
		j.secret, j.acceptHS = []byte(cfg.HMACSecret), true
		j.methods = append(j.methods, AlgHS256)
	}
	return j, nil
}

// Alg es el algoritmo con el que se firman los tokens nuevos.
func (j *JWT) Alg() string { return j.alg }

// KID es el kid de la clave de firma (vacío con HS256).
func (j *JWT) KID() string { return j.kid }

// keyFunc elige la clave de verificación por algoritmo y kid. Un kid ausente o
// desconocido, o un algoritmo no habilitado, no devuelve clave. Con HS256 solo
// se usa el secreto HMAC: nunca una clave pública (confusión de algoritmo).
func (j *JWT) keyFunc(t *jwt.Token) (any, error) {
	switch t.Method.Alg() {
	case AlgHS256:
		if j.acceptHS {
			return j.secret, nil
		}
	case AlgES256:
		if kid, _ := t.Header["kid"].(string); kid != "" {
			if k, ok := j.pubs[kid]; ok {
				return k, nil
			}
		}
	}
	return nil, ErrInvalidToken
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
	var tok *jwt.Token
	var signKey any = j.secret
	if j.alg == AlgES256 {
		tok = jwt.NewWithClaims(jwt.SigningMethodES256, c)
		tok.Header["kid"] = j.kid
		signKey = j.signKey
	} else {
		tok = jwt.NewWithClaims(jwt.SigningMethodHS256, c)
	}
	s, err := tok.SignedString(signKey)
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
		j.keyFunc,
		jwt.WithValidMethods(j.methods),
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
