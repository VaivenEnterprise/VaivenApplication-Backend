// Package http es el adaptador HTTP del módulo auth (spec 003, T010): traduce
// las rutas de api/paths/auth.yaml y users.yaml a los casos de uso y expone el
// middleware Authenticate, RequireRole y RequireActive para los demás módulos.
package http

import (
	"context"
	"errors"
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
	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
	images "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/domain"
)

// Service son los casos de uso que usan los handlers. *usecase.Service lo cumple.
type Service interface {
	Register(ctx context.Context, in usecase.RegisterInput) (usecase.AuthResult, error)
	Login(ctx context.Context, in usecase.LoginInput) (usecase.AuthResult, error)
	Refresh(ctx context.Context, token string) (usecase.Tokens, error)
	Logout(ctx context.Context, token string) error
	Me(ctx context.Context, userID string) (domain.User, error)
	UpdateProfile(ctx context.Context, userID string, in usecase.ProfileChanges) (domain.User, error)
	Deactivate(ctx context.Context, userID, password string) error
	PublicProfile(ctx context.Context, id string) (domain.PublicUser, error)
	// AvatarURLs calcula url y thumbUrl de la foto de perfil (spec 025).
	AvatarURLs(img images.Image) (images.URLs, bool)
	// Segundo factor TOTP (spec 019).
	LoginMFA(ctx context.Context, in usecase.LoginMFAInput) (usecase.AuthResult, error)
	EnrollMFA(ctx context.Context, userID, password string) (usecase.MFAEnrollment, error)
	ConfirmMFA(ctx context.Context, userID, code string) ([]string, error)
	DisableMFA(ctx context.Context, userID, password, code string) error
}

type handlers struct {
	svc     Service
	dec     decoder
	log     *slog.Logger
	account accountLimiter
}

// fail responde el error con el envoltorio único y registra solo los fallos
// internos (los de dominio son respuestas esperadas). Los mensajes de error de
// los casos de uso nunca llevan contraseñas ni tokens (RNF-01).
func (h handlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, usecase.ErrMFATooManyAttempts) {
		w.Header().Set("Retry-After", strconv.Itoa(int(usecase.MFAAttemptWindow/time.Second)))
		respond.Failure(w, r, http.StatusTooManyRequests, "rate_limited",
			"Hiciste demasiados intentos de verificación. Espera unos minutos e intenta de nuevo.")
		return
	}
	var de *shared.Error
	if !asDomain(err, &de) {
		h.log.ErrorContext(r.Context(), "auth: error interno", "error", err, "path", r.URL.Path)
	}
	respond.Error(w, r, err)
}

func (h handlers) register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := h.dec.decode(r.Body, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	res, err := h.svc.Register(r.Context(), usecase.RegisterInput{
		Email: req.Email, Password: req.Password, DisplayName: req.DisplayName,
		AcceptTerms: req.AcceptTerms, IsAdult: req.IsAdult,
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if res.VerificationRequired {
		// Spec 026, RF-02: sin sesión hasta verificar el correo.
		respond.JSON(w, http.StatusCreated, pendingVerificationResponse{User: toUserResponse(res.User, h.svc.AvatarURLs), VerificationRequired: true})
		return
	}
	respond.JSON(w, http.StatusCreated, authResponse{User: toUserResponse(res.User, h.svc.AvatarURLs), Tokens: toTokensResponse(res.Tokens)})
}

// pendingVerificationResponse es el 201 del registro con la verificación
// obligatoria: sin tokens (spec 026, RF-02).
type pendingVerificationResponse struct {
	User                 userResponse `json:"user"`
	VerificationRequired bool         `json:"verificationRequired"`
}

func (h handlers) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := h.dec.decode(r.Body, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	if !h.account.allow(r.Context(), req.Email) {
		// Spec 027, RF-01: el bloqueo por cuenta también es una señal de la
		// alerta de autenticación (sin correo: solo la IP truncada).
		middleware.LogSecurityEvent(r.Context(), h.log, "ratelimit.blocked", "blocked", "medium", "auth-account", middleware.ClientSubject(r))
		w.Header().Set("Retry-After", strconv.Itoa(int(AccountLoginWindow/time.Second)))
		respond.Failure(w, r, http.StatusTooManyRequests, "rate_limited",
			"Hiciste demasiados intentos de inicio de sesión con esta cuenta. Espera unos minutos e intenta de nuevo.")
		return
	}
	res, err := h.svc.Login(r.Context(), usecase.LoginInput{Email: req.Email, Password: req.Password})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if res.MFARequired {
		w.Header().Set("Cache-Control", "no-store")
		respond.JSON(w, http.StatusOK, mfaChallengeResponse{
			MFARequired: true, MFAToken: res.MFAToken, ExpiresIn: int64(res.MFAExpiresIn / time.Second),
		})
		return
	}
	respond.JSON(w, http.StatusOK, authResponse{User: toUserResponse(res.User, h.svc.AvatarURLs), Tokens: toTokensResponse(res.Tokens)})
}

// loginMFA es el segundo paso del login (spec 019, RF-05).
func (h handlers) loginMFA(w http.ResponseWriter, r *http.Request) {
	var req loginMFARequest
	if err := h.dec.decode(r.Body, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	res, err := h.svc.LoginMFA(r.Context(), usecase.LoginMFAInput{Token: req.MFAToken, Code: req.Code})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond.JSON(w, http.StatusOK, authResponse{User: toUserResponse(res.User, h.svc.AvatarURLs), Tokens: toTokensResponse(res.Tokens)})
}

func (h handlers) enrollMFA(w http.ResponseWriter, r *http.Request) {
	var req mfaEnrollRequest
	if err := h.dec.decode(r.Body, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	id, _ := auth.UserID(r.Context())
	e, err := h.svc.EnrollMFA(r.Context(), id, req.Password)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond.JSON(w, http.StatusOK, mfaEnrollmentResponse{OTPAuthURI: e.OTPAuthURI, ExpiresIn: int64(e.ExpiresIn / time.Second)})
}

func (h handlers) confirmMFA(w http.ResponseWriter, r *http.Request) {
	var req mfaConfirmRequest
	if err := h.dec.decode(r.Body, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	id, _ := auth.UserID(r.Context())
	codes, err := h.svc.ConfirmMFA(r.Context(), id, req.Code)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond.JSON(w, http.StatusOK, mfaRecoveryCodesResponse{RecoveryCodes: codes})
}

func (h handlers) disableMFA(w http.ResponseWriter, r *http.Request) {
	var req mfaDisableRequest
	if err := h.dec.decode(r.Body, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	id, _ := auth.UserID(r.Context())
	if err := h.svc.DisableMFA(r.Context(), id, req.Password, req.Code); err != nil {
		h.fail(w, r, err)
		return
	}
	respond.JSON(w, http.StatusNoContent, nil)
}

func (h handlers) refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := h.dec.decode(r.Body, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	tk, err := h.svc.Refresh(r.Context(), req.RefreshToken)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, refreshResponse{Tokens: toTokensResponse(tk)})
}

func (h handlers) logout(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := h.dec.decode(r.Body, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.svc.Logout(r.Context(), req.RefreshToken); err != nil {
		h.fail(w, r, err)
		return
	}
	respond.JSON(w, http.StatusNoContent, nil)
}

func (h handlers) getMe(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.UserID(r.Context())
	u, err := h.svc.Me(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, toUserResponse(u, h.svc.AvatarURLs))
}

func (h handlers) updateMe(w http.ResponseWriter, r *http.Request) {
	var req updateMeRequest
	if err := h.dec.decode(r.Body, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	changes, err := req.changes()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	id, _ := auth.UserID(r.Context())
	u, err := h.svc.UpdateProfile(r.Context(), id, changes)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, toUserResponse(u, h.svc.AvatarURLs))
}

func (h handlers) deleteMe(w http.ResponseWriter, r *http.Request) {
	var req deleteMeRequest
	if err := h.dec.decode(r.Body, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	id, _ := auth.UserID(r.Context())
	if err := h.svc.Deactivate(r.Context(), id, req.Password); err != nil {
		h.fail(w, r, err)
		return
	}
	respond.JSON(w, http.StatusNoContent, nil)
}

func (h handlers) getUser(w http.ResponseWriter, r *http.Request) {
	// nosemgrep: vaiven-handler-id-without-authenticated-user -- perfil público por diseño: solo campos públicos
	p, err := h.svc.PublicProfile(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, toPublicUserResponse(p, h.svc.AvatarURLs))
}
