package http

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/middleware"
	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/usecase/ratelimit"
)

// ModuleDeps son las dependencias del módulo auth.
type ModuleDeps struct {
	Service Service
	Tokens  TokenParser
	Log     *slog.Logger
	// Límite de register, login y refresh (RF-07): Redis con respaldo local.
	Limiter         ratelimit.Limiter
	LimiterFallback ratelimit.Limiter
	LimitPerMinute  int
	// AccountLoginLimit son los intentos de login por cuenta en
	// AccountLoginWindow (15 min); 0 desactiva el límite por cuenta.
	AccountLoginLimit int
	// Revocations comprueba tokens revocados antes de vencer (spec 018,
	// C-12); nil no comprueba nada.
	Revocations RevocationChecker
	// CredentialGeneration protects tokens after password reset, even while sending is disabled.
	CredentialGeneration CredentialGenerationChecker
	// Email is nil when the transactional email routes are disabled.
	Email EmailService
	// VerifiedAppURL es a dónde lleva la página del enlace del correo (spec
	// 026); vacía = vaiven://login?verified=1.
	VerifiedAppURL string
}

// Module registra las rutas de auth, cuenta y usuarios bajo /api/v1 (RF-11).
type Module struct {
	h            handlers
	email        emailHandlers
	authenticate func(http.Handler) http.Handler
	limit        func(http.Handler) http.Handler
	mfaLimit     func(http.Handler) http.Handler
}

// NewModule crea el módulo. Falla si falta una dependencia obligatoria.
func NewModule(d ModuleDeps) (*Module, error) {
	if d.Service == nil || d.Tokens == nil || d.Log == nil || d.Limiter == nil || d.LimitPerMinute <= 0 {
		return nil, errors.New("auth: faltan dependencias del módulo HTTP")
	}
	dec := newDecoder()
	return &Module{
		h: handlers{svc: d.Service, dec: dec, log: d.Log, account: accountLimiter{
			primary: d.Limiter, fallback: d.LimiterFallback, limit: d.AccountLoginLimit,
		}},
		email:        newEmailHandlers(d, dec),
		authenticate: authenticateWithGeneration(d.Tokens, d.Revocations, d.CredentialGeneration, d.Log),
		limit: middleware.RateLimit(d.Limiter, d.LimiterFallback, middleware.RateLimitConfig{
			Limit: d.LimitPerMinute, Window: time.Minute, KeyPrefix: "auth:",
		}, d.Log),
		// Segundo paso del login: límite por IP aparte del de login (spec 019).
		mfaLimit: middleware.RateLimit(d.Limiter, d.LimiterFallback, middleware.RateLimitConfig{
			Limit: d.LimitPerMinute, Window: time.Minute, KeyPrefix: "auth-mfa:",
		}, d.Log),
	}, nil
}

// Name identifica el módulo.
func (m *Module) Name() string { return "auth" }

// Authenticate es el middleware que los demás módulos montan en sus rutas
// protegidas (llega por cmd/api/modules.go).
func (m *Module) Authenticate() func(http.Handler) http.Handler { return m.authenticate }

// Register monta las rutas de api/paths/auth.yaml y users.yaml.
func (m *Module) Register(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(m.limit)
		r.Post("/auth/register", m.h.register)
		r.Post("/auth/login", m.h.login)
		r.Post("/auth/refresh", m.h.refresh)
	})
	r.With(m.mfaLimit).Post("/auth/login/mfa", m.h.loginMFA)
	r.Post("/auth/logout", m.h.logout)
	m.email.register(r, m.authenticate)

	r.Group(func(r chi.Router) {
		r.Use(m.authenticate)
		r.Get("/me", m.h.getMe)
		r.Patch("/me", m.h.updateMe)
		r.Delete("/me", m.h.deleteMe)
		// Segundo factor TOTP (spec 019). Sin RequireRole: un admin sin el
		// factor debe poder enrolarlo.
		r.Post("/me/mfa/totp", m.h.enrollMFA)
		r.Post("/me/mfa/totp/confirm", m.h.confirmMFA)
		r.Delete("/me/mfa/totp", m.h.disableMFA)
		r.Get("/users/{id}", m.h.getUser)
	})
}

// asDomain indica si err es (o envuelve) un error de dominio.
func asDomain(err error, target **shared.Error) bool {
	return errors.As(err, target)
}
