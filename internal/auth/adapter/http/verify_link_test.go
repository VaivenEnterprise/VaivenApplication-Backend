package http

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/middleware"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/redis"
)

func emailRouter(t *testing.T, email *fakeAccountEmail, svc *fakeService, appURL string) *harness {
	t.Helper()
	hs := &harness{jwt: revJWT(t), svc: svc}
	m, err := NewModule(ModuleDeps{
		Service: svc, Tokens: hs.jwt, Log: slog.Default(),
		Limiter: redis.NewMemoryLimiter(), LimitPerMinute: 100, Email: email, VerifiedAppURL: appURL,
	})
	require.NoError(t, err)
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Route("/api/v1", m.Register)
	hs.h = r
	return hs
}

const linkRoute = "/api/v1/auth/email-verification/link?t="

func TestVerifyLinkPage(t *testing.T) { // spec 026, RF-07, RNF-03, CA-03, CA-04
	email := &fakeAccountEmail{}
	hs := emailRouter(t, email, &fakeService{}, "")

	rec := hs.do(http.MethodGet, linkRoute+"abc.def.0123", "", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "abc.def.0123", email.linkToken)
	body := rec.Body.String()
	require.Contains(t, body, "Tu correo está verificado")
	require.Contains(t, body, `href="vaiven://login?verified=1"`)
	require.NotContains(t, body, "<script")
	h := rec.Header()
	require.Equal(t, "text/html; charset=utf-8", h.Get("Content-Type"))
	require.Equal(t, "no-store", h.Get("Cache-Control"))
	require.Equal(t, "no-referrer", h.Get("Referrer-Policy"))
	require.Contains(t, h.Get("Content-Security-Policy"), "default-src 'none'")
	require.NotContains(t, h.Get("Content-Security-Policy"), "script-src")
	require.Equal(t, "1; url=vaiven://login?verified=1", h.Get("Refresh"))

	// Enlace inválido: misma página con «ya no sirve», sin redirección automática.
	email.linkErr = usecase.ErrInvalidEmailCode
	rec = hs.do(http.MethodGet, linkRoute+"malo", "", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "Este enlace ya no sirve")
	require.NotContains(t, rec.Body.String(), "verificado.")
	require.Empty(t, rec.Header().Get("Refresh"))

	// Correo caído: 503 en el formato de siempre.
	email.linkErr = usecase.ErrEmailUnavailable.Wrap(errors.New("mongo"))
	rec = hs.do(http.MethodGet, linkRoute+"x", "", "")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Contains(t, rec.Body.String(), `"service_unavailable"`)
}

func TestVerifyLinkPageUsesConfiguredAppURL(t *testing.T) {
	hs := emailRouter(t, &fakeAccountEmail{}, &fakeService{}, "exp://192.168.1.5:8081/--/login")
	rec := hs.do(http.MethodGet, linkRoute+"t", "", "")
	require.Contains(t, rec.Body.String(), `href="exp://192.168.1.5:8081/--/login"`)
}

func TestVerifyLinkDisabledWithoutEmail(t *testing.T) {
	hs := newHarness(t, 100)
	rec := hs.do(http.MethodGet, linkRoute+"t", "", "")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	rec = hs.do(http.MethodPost, "/api/v1/auth/email-verification/resend", `{"email":"a@example.com"}`, "")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

func TestResendVerificationRoute(t *testing.T) { // RF-08, CA-06
	email := &fakeAccountEmail{}
	hs := emailRouter(t, email, &fakeService{}, "")
	const route = "/api/v1/auth/email-verification/resend"
	for range emailIdentityRequests {
		rec := hs.do(http.MethodPost, route, `{"email":"Ana@Example.com"}`, "")
		require.Equal(t, http.StatusAccepted, rec.Code)
		require.Empty(t, rec.Body.String())
		require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	}
	require.Equal(t, "Ana@Example.com", email.resent)
	// Límite por correo (mismo correo con otras mayúsculas cuenta igual).
	rec := hs.do(http.MethodPost, route, `{"email":"ana@example.com"}`, "")
	require.Equal(t, http.StatusTooManyRequests, rec.Code)
	// Otro correo sigue pudiendo.
	rec = hs.do(http.MethodPost, route, `{"email":"otra@example.com"}`, "")
	require.Equal(t, http.StatusAccepted, rec.Code)
	for _, body := range []string{`{}`, `{"email":""}`, `[`, `{"email":"` + strings.Repeat("a", 300) + `"}`} {
		rec := hs.do(http.MethodPost, route, body, "")
		require.Equal(t, http.StatusBadRequest, rec.Code, body)
	}
}

func TestRegisterWithoutSessionAndLogin403(t *testing.T) { // RF-02, RF-03
	svc := &fakeService{pendingVerification: true}
	hs := emailRouter(t, &fakeAccountEmail{}, svc, "")
	rec := hs.do(http.MethodPost, "/api/v1/auth/register",
		`{"email":"ana@example.com","password":"una-contrasena-larga","displayName":"Ana","acceptTerms":true,"isAdult":true}`, "")
	require.Equal(t, http.StatusCreated, rec.Code)
	var body map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "true", string(body["verificationRequired"]))
	require.NotContains(t, body, "tokens")
	require.Contains(t, body, "user")

	svc.err = domain.EmailNotVerified("a***@example.com")
	rec = hs.do(http.MethodPost, "/api/v1/auth/login", `{"email":"ana@example.com","password":"una-contrasena-larga"}`, "")
	require.Equal(t, http.StatusForbidden, rec.Code)
	var env struct {
		Error struct {
			Code    string                          `json:"code"`
			Message string                          `json:"message"`
			Details []struct{ Field, Issue string } `json:"details"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
	require.Equal(t, "forbidden", env.Error.Code)
	require.Contains(t, env.Error.Message, "a***@example.com")
	require.Len(t, env.Error.Details, 1)
	require.Equal(t, "email_not_verified", env.Error.Details[0].Issue)
}

func TestSafeAppURL(t *testing.T) { // RNF-03: defensa en profundidad del destino
	for _, ok := range []string{"vaiven://login?verified=1", "exp://192.168.1.5:8081/--/login", "exps://x.example.com/a", "https://vaiven.example.com/listo"} {
		require.Equal(t, ok, safeAppURL(ok))
	}
	for _, bad := range []string{"", "javascript:alert(1)", "data:text/html,x", "http://x.example.com", `vaiven://login"onmouseover`, "vaiven://a b", "https://x.example.com/<script>", "%zz"} {
		require.Equal(t, defaultVerifiedAppURL, safeAppURL(bad), bad)
	}
	hs := emailRouter(t, &fakeAccountEmail{}, &fakeService{}, "javascript:alert(1)")
	rec := hs.do(http.MethodGet, linkRoute+"t", "", "")
	require.Contains(t, rec.Body.String(), `href="vaiven://login?verified=1"`)
	require.NotContains(t, rec.Body.String(), "javascript")
}
