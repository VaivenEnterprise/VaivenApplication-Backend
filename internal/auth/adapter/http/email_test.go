package http

import (
	"context"
	"log/slog"
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/middleware"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/redis"
)

type fakeAccountEmail struct {
	requested string
	confirmed string
	// Spec 026.
	linkToken string
	linkErr   error
	resent    string
}

func (f *fakeAccountEmail) VerifyLink(_ context.Context, token string) error {
	f.linkToken = token
	return f.linkErr
}

func (f *fakeAccountEmail) ResendVerification(_ context.Context, email string) error {
	f.resent = email
	return nil
}

func (f *fakeAccountEmail) RequestVerification(_ context.Context, id string) error {
	f.requested = id
	return nil
}

func (f *fakeAccountEmail) ConfirmVerification(_ context.Context, id, code string) error {
	if !domain.ValidEmailCode(code) {
		return usecase.ErrInvalidEmailCode
	}
	f.confirmed = id
	return nil
}

func (f *fakeAccountEmail) RequestPasswordReset(_ context.Context, email string) error {
	f.requested = email
	return nil
}

func (f *fakeAccountEmail) ConfirmPasswordReset(_ context.Context, email, code, _ string) error {
	if !domain.ValidEmailCode(code) {
		return usecase.ErrInvalidEmailCode
	}
	f.confirmed = email
	return nil
}

func (*fakeAccountEmail) RateKey(_ domain.EmailPurpose, target string) string {
	return target
}

func TestAccountEmailRoutes(t *testing.T) {
	const (
		verifyRequest = "/api/v1/auth/email-verification/request"
		verifyConfirm = "/api/v1/auth/email-verification/confirm"
		resetRequest  = "/api/v1/auth/password-reset/request"
		resetConfirm  = "/api/v1/auth/password-reset/confirm"
		resetBody     = `{"email":"person@example.net"}`
	)
	disabled := newHarness(t, 100)
	disabledBearer := disabled.bearer(t, "account-id", "user")
	for _, row := range []struct{ route, bearer string }{
		{verifyRequest, disabledBearer}, {verifyConfirm, disabledBearer}, {resetRequest, ""}, {resetConfirm, ""},
	} {
		rec := disabled.do(http.MethodPost, row.route, "", row.bearer)
		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
		require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	}

	email := &fakeAccountEmail{}
	base := &harness{jwt: revJWT(t)}
	m, err := NewModule(ModuleDeps{
		Service: &fakeService{}, Tokens: base.jwt, Log: slog.Default(),
		Limiter: redis.NewMemoryLimiter(), LimitPerMinute: 100, Email: email,
	})
	require.NoError(t, err)
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Route("/api/v1", m.Register)
	base.h = r
	bearer := base.bearer(t, "account-id", "user")

	require.Equal(t, http.StatusUnauthorized, base.do(http.MethodPost, verifyRequest, "", "").Code)
	rec := base.do(http.MethodPost, verifyRequest, "", bearer)
	require.Equal(t, http.StatusAccepted, rec.Code)
	require.Empty(t, rec.Body.String())
	require.Equal(t, "account-id", email.requested)
	rec = base.do(http.MethodPost, verifyConfirm, `{"code":"00123456"}`, bearer)
	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Equal(t, "account-id", email.confirmed)

	for range emailIdentityRequests {
		rec = base.do(http.MethodPost, resetRequest, resetBody, "")
		require.Equal(t, http.StatusAccepted, rec.Code)
		require.Empty(t, rec.Body.String())
	}
	rec = base.do(http.MethodPost, resetRequest, resetBody, "")
	require.Equal(t, http.StatusTooManyRequests, rec.Code)
	require.Equal(t, "900", rec.Header().Get("Retry-After"))
	require.Equal(t, "person@example.net", email.requested)
	rec = base.do(http.MethodPost, resetConfirm, `{"email":"person@example.net","code":"00123456","newPassword":"example-long"}`, "")
	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Empty(t, rec.Body.String())
	require.Equal(t, "person@example.net", email.confirmed)
}
