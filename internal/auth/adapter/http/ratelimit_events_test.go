package http

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/middleware"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/redis"
)

// TestAuthLimitsEmitSecurityEvents cubre spec 027, RF-01 y CA-01: los 429 por
// cuenta (login) y por identidad (correo) registran ratelimit.blocked con
// categoría auth-*, sin el correo.
func TestAuthLimitsEmitSecurityEvents(t *testing.T) {
	var logBuf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logBuf, nil))
	hs := &harness{jwt: revJWT(t), svc: &fakeService{}}
	m, err := NewModule(ModuleDeps{
		Service: hs.svc, Tokens: hs.jwt, Log: log,
		Limiter: redis.NewMemoryLimiter(), LimitPerMinute: 100, AccountLoginLimit: 1,
		Email: &fakeAccountEmail{},
	})
	require.NoError(t, err)
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Route("/api/v1", m.Register)
	hs.h = r

	const email = "victima@example.com"
	body := `{"email":"` + email + `","password":"una-contrasena-larga"}`
	require.Equal(t, http.StatusOK, hs.do(http.MethodPost, "/api/v1/auth/login", body, "").Code)
	require.Equal(t, http.StatusTooManyRequests, hs.do(http.MethodPost, "/api/v1/auth/login", body, "").Code)
	logs := logBuf.String()
	require.Contains(t, logs, `"event":"ratelimit.blocked"`)
	require.Contains(t, logs, `"category":"auth-account"`)
	require.NotContains(t, logs, email)

	logBuf.Reset()
	reset := `{"email":"` + email + `"}`
	for range emailIdentityRequests {
		require.Equal(t, http.StatusAccepted, hs.do(http.MethodPost, "/api/v1/auth/password-reset/request", reset, "").Code)
	}
	require.Equal(t, http.StatusTooManyRequests, hs.do(http.MethodPost, "/api/v1/auth/password-reset/request", reset, "").Code)
	logs = logBuf.String()
	require.Equal(t, 1, strings.Count(logs, `"category":"auth-email-identity"`))
	require.NotContains(t, logs, email)
}
