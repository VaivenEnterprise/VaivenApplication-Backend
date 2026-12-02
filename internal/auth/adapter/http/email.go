package http

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/middleware"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/respond"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
)

// EmailService is the account email workflow exposed by the auth adapter.
type EmailService interface {
	RequestVerification(ctx context.Context, userID string) error
	ConfirmVerification(ctx context.Context, userID, code string) error
	RequestPasswordReset(ctx context.Context, email string) error
	ConfirmPasswordReset(ctx context.Context, email, code, password string) error
	RateKey(purpose domain.EmailPurpose, target string) string
	// Verificación obligatoria con enlace (spec 026).
	VerifyLink(ctx context.Context, token string) error
	ResendVerification(ctx context.Context, email string) error
}

const (
	emailIdentityWindow        = 15 * time.Minute
	emailIdentityRequests      = 5
	emailIdentityConfirmations = 10
)

type emailHandlers struct {
	svc          EmailService
	dec          decoder
	identity     accountLimiter
	requestLimit func(http.Handler) http.Handler
	confirmLimit func(http.Handler) http.Handler
	appURL       string // destino de la página del enlace (spec 026)
	log          *slog.Logger
}

func newEmailHandlers(d ModuleDeps, dec decoder) emailHandlers {
	appURL := safeAppURL(d.VerifiedAppURL)
	return emailHandlers{
		svc: d.Email, dec: dec, appURL: appURL, log: d.Log,
		identity: accountLimiter{primary: d.Limiter, fallback: d.LimiterFallback},
		requestLimit: middleware.RateLimit(d.Limiter, d.LimiterFallback, middleware.RateLimitConfig{
			Limit: d.LimitPerMinute, Window: time.Minute, KeyPrefix: "auth-email-request-ip:",
		}, d.Log),
		confirmLimit: middleware.RateLimit(d.Limiter, d.LimiterFallback, middleware.RateLimitConfig{
			Limit: d.LimitPerMinute, Window: time.Minute, KeyPrefix: "auth-email-confirm-ip:",
		}, d.Log),
	}
}

func (h emailHandlers) register(r chi.Router, authenticate func(http.Handler) http.Handler) {
	r.Group(func(r chi.Router) {
		r.Use(emailNoStore)
		r.With(authenticate, h.available, h.requestLimit).Post("/auth/email-verification/request", h.requestVerification)
		r.With(authenticate, h.available, h.confirmLimit).Post("/auth/email-verification/confirm", h.confirmVerification)
		r.With(h.available, h.confirmLimit).Get("/auth/email-verification/link", h.verifyLink)
		r.With(h.available, h.requestLimit).Post("/auth/email-verification/resend", h.resendVerification)
		r.With(h.available, h.requestLimit).Post("/auth/password-reset/request", h.requestPasswordReset)
		r.With(h.available, h.confirmLimit).Post("/auth/password-reset/confirm", h.confirmPasswordReset)
	})
}

func emailNoStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (h emailHandlers) available(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.svc == nil {
			respond.Error(w, r, usecase.ErrEmailUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h emailHandlers) allow(w http.ResponseWriter, r *http.Request, purpose domain.EmailPurpose, target string, confirm bool) bool {
	prefix := "auth-email-request:"
	limiter := h.identity
	limiter.limit = emailIdentityRequests
	if confirm {
		prefix = "auth-email-confirm:"
		limiter.limit = emailIdentityConfirmations
	}
	if limiter.allowKey(r.Context(), prefix+h.svc.RateKey(purpose, target), emailIdentityWindow) {
		return true
	}
	// Spec 027, RF-01: el bloqueo por identidad cuenta para la alerta de
	// autenticación; el sujeto es la IP truncada, nunca el correo.
	middleware.LogSecurityEvent(r.Context(), h.log, "ratelimit.blocked", "blocked", "medium", "auth-email-identity", middleware.ClientSubject(r))
	w.Header().Set("Retry-After", strconv.Itoa(int(emailIdentityWindow/time.Second)))
	respond.Failure(w, r, http.StatusTooManyRequests, "rate_limited", "Hiciste demasiadas solicitudes. Espera un momento e intenta de nuevo.")
	return false
}

func (h emailHandlers) requestVerification(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserID(r.Context())
	if h.allow(w, r, domain.PurposeEmailVerification, userID, false) {
		emailResult(w, r, h.svc.RequestVerification(r.Context(), userID), http.StatusAccepted)
	}
}

func (h emailHandlers) confirmVerification(w http.ResponseWriter, r *http.Request) {
	var in emailCodeRequest
	if err := h.dec.decode(r.Body, &in); err != nil {
		respond.Error(w, r, err)
		return
	}
	userID, _ := auth.UserID(r.Context())
	if h.allow(w, r, domain.PurposeEmailVerification, userID, true) {
		emailResult(w, r, h.svc.ConfirmVerification(r.Context(), userID, in.Code), http.StatusNoContent)
	}
}

func (h emailHandlers) requestPasswordReset(w http.ResponseWriter, r *http.Request) {
	var in passwordResetRequest
	if err := h.dec.decode(r.Body, &in); err != nil {
		respond.Error(w, r, err)
		return
	}
	if h.allow(w, r, domain.PurposePasswordReset, in.Email, false) {
		emailResult(w, r, h.svc.RequestPasswordReset(r.Context(), in.Email), http.StatusAccepted)
	}
}

func (h emailHandlers) confirmPasswordReset(w http.ResponseWriter, r *http.Request) {
	var in confirmPasswordResetRequest
	if err := h.dec.decode(r.Body, &in); err != nil {
		respond.Error(w, r, err)
		return
	}
	if h.allow(w, r, domain.PurposePasswordReset, in.Email, true) {
		emailResult(w, r, h.svc.ConfirmPasswordReset(r.Context(), in.Email, in.Code, in.NewPassword), http.StatusNoContent)
	}
}

func emailResult(w http.ResponseWriter, r *http.Request, err error, status int) {
	if err != nil {
		respond.Error(w, r, err)
		return
	}
	respond.JSON(w, status, nil)
}
