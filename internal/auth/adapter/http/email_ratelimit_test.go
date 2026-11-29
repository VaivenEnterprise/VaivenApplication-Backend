package http

import (
	"log/slog"
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/middleware"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/redis"
)

// newEmailLimitHarness monta las rutas de correo con un límite por IP y minuto dado.
func newEmailLimitHarness(t *testing.T, perMinute int) (*harness, string) {
	t.Helper()
	hs := &harness{jwt: revJWT(t)}
	m, err := NewModule(ModuleDeps{
		Service: &fakeService{}, Tokens: hs.jwt, Log: slog.Default(),
		Limiter: redis.NewMemoryLimiter(), LimitPerMinute: perMinute, Email: &fakeAccountEmail{},
	})
	require.NoError(t, err)
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Route("/api/v1", m.Register)
	hs.h = r
	return hs, hs.bearer(t, "account-id", "user")
}

// SPEC-20 T018: 429 directos por IP en las rutas de correo que no los tenían.
func TestEmailRoutesIPRateLimit(t *testing.T) {
	const perMinute = 3
	for _, c := range []struct {
		name, route, body string
		protected         bool
		ok                int
	}{
		{"verificación: solicitar", "/api/v1/auth/email-verification/request", "", true, http.StatusAccepted},
		{"verificación: confirmar", "/api/v1/auth/email-verification/confirm", `{"code":"00123456"}`, true, http.StatusNoContent},
		{"restablecer: solicitar", "/api/v1/auth/password-reset/request", `{"email":"person@example.net"}`, false, http.StatusAccepted},
		{"restablecer: confirmar", "/api/v1/auth/password-reset/confirm", `{"email":"person@example.net","code":"00123456","newPassword":"example-long"}`, false, http.StatusNoContent},
	} {
		t.Run(c.name, func(t *testing.T) {
			hs, bearer := newEmailLimitHarness(t, perMinute)
			if !c.protected {
				bearer = ""
			}
			for i := 1; i <= perMinute; i++ {
				rec := hs.do(http.MethodPost, c.route, c.body, bearer)
				require.Equal(t, c.ok, rec.Code, "petición %d", i)
			}
			rec := hs.do(http.MethodPost, c.route, c.body, bearer)
			require.Equal(t, http.StatusTooManyRequests, rec.Code)
			require.NotEmpty(t, rec.Header().Get("Retry-After"))
			require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			code, _ := errOf(t, rec)
			require.Equal(t, "rate_limited", code)
		})
	}
}

// SPEC-20 T018: el límite por identidad (cuenta o correo) de las confirmaciones, aunque la IP no se agote.
func TestEmailConfirmIdentityRateLimit(t *testing.T) {
	for _, c := range []struct {
		name, route, body string
		protected         bool
		ok                int
	}{
		{"verificación: confirmar", "/api/v1/auth/email-verification/confirm", `{"code":"00123456"}`, true, http.StatusNoContent},
		{"restablecer: confirmar", "/api/v1/auth/password-reset/confirm", `{"email":"person@example.net","code":"00123456","newPassword":"example-long"}`, false, http.StatusNoContent},
	} {
		t.Run(c.name, func(t *testing.T) {
			hs, bearer := newEmailLimitHarness(t, 1000)
			if !c.protected {
				bearer = ""
			}
			for i := 1; i <= emailIdentityConfirmations; i++ {
				rec := hs.do(http.MethodPost, c.route, c.body, bearer)
				require.Equal(t, c.ok, rec.Code, "confirmación %d", i)
			}
			rec := hs.do(http.MethodPost, c.route, c.body, bearer)
			require.Equal(t, http.StatusTooManyRequests, rec.Code)
			require.Equal(t, "900", rec.Header().Get("Retry-After"))
			code, _ := errOf(t, rec)
			require.Equal(t, "rate_limited", code)
		})
	}
}

// SPEC-20 T018: sin sesión no se llega al límite de las rutas protegidas.
func TestEmailVerificationRoutesCheckSessionBeforeLimit(t *testing.T) {
	hs, _ := newEmailLimitHarness(t, 1)
	for range 3 {
		require.Equal(t, http.StatusUnauthorized, hs.do(http.MethodPost, "/api/v1/auth/email-verification/request", "", "").Code)
		require.Equal(t, http.StatusUnauthorized, hs.do(http.MethodPost, "/api/v1/auth/email-verification/confirm", `{"code":"00123456"}`, "").Code)
	}
}
