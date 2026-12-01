package http

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/middleware"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/security"
)

// Spec 019: rutas del segundo factor y RequireRole con amr.

func TestLoginWithMFAReturnsChallenge(t *testing.T) {
	hs := newHarness(t, 100)
	hs.svc.loginResult = usecase.AuthResult{MFARequired: true, MFAToken: "u1.abc", MFAExpiresIn: 5 * time.Minute}
	rec := hs.do(http.MethodPost, "/api/v1/auth/login", `{"email":"ana@example.com","password":"una-contrasena-larga"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["mfaRequired"] != true || body["mfaToken"] != "u1.abc" || body["expiresIn"] != float64(300) {
		t.Errorf("cuerpo = %v", body)
	}
	for _, forbidden := range []string{"user", "tokens", "accessToken", "refreshToken"} {
		if _, ok := body[forbidden]; ok {
			t.Errorf("la respuesta del primer paso no debe llevar %q", forbidden)
		}
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
}

func TestLoginWithoutMFAUnchanged(t *testing.T) {
	hs := newHarness(t, 100)
	rec := hs.do(http.MethodPost, "/api/v1/auth/login", `{"email":"ana@example.com","password":"una-contrasena-larga"}`, "")
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusOK || body["tokens"] == nil || body["user"] == nil || body["mfaRequired"] != nil {
		t.Errorf("sin MFA el login debe ser como siempre: %d %v", rec.Code, body)
	}
	if user, _ := body["user"].(map[string]any); user["mfaEnabled"] != false {
		t.Errorf("user.mfaEnabled = %v", user["mfaEnabled"])
	}
}

func TestLoginMFARoute(t *testing.T) {
	hs := newHarness(t, 100)
	rec := hs.do(http.MethodPost, "/api/v1/auth/login/mfa", `{"mfaToken":"u1.abc","code":"123456"}`, "")
	if rec.Code != http.StatusOK || hs.svc.gotMFA.Token != "u1.abc" || hs.svc.gotMFA.Code != "123456" {
		t.Fatalf("status = %d, entrada = %+v", rec.Code, hs.svc.gotMFA)
	}
	if !strings.Contains(rec.Body.String(), `"accessToken":"acc"`) || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("respuesta = %s %v", rec.Body, rec.Header())
	}
	for _, body := range []string{``, `{}`, `{"mfaToken":"x"}`, `{"code":"123456"}`, `{"mfaToken":"x","code":"` + strings.Repeat("9", 40) + `"}`} {
		rec := hs.do(http.MethodPost, "/api/v1/auth/login/mfa", body, "")
		if code, _ := errOf(t, rec); rec.Code != http.StatusBadRequest || code != "validation_failed" {
			t.Errorf("cuerpo %q = %d %s", body, rec.Code, code)
		}
	}
	hs.svc.err = domain.ErrInvalidMFACode
	if rec := hs.do(http.MethodPost, "/api/v1/auth/login/mfa", `{"mfaToken":"u1.abc","code":"123456"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("código incorrecto = %d", rec.Code)
	}
}

func TestLoginMFARouteIPLimit(t *testing.T) {
	hs := newHarness(t, 2)
	for i := 0; i < 2; i++ {
		if rec := hs.do(http.MethodPost, "/api/v1/auth/login/mfa", `{"mfaToken":"u1.abc","code":"123456"}`, ""); rec.Code != http.StatusOK {
			t.Fatalf("intento %d = %d", i, rec.Code)
		}
	}
	rec := hs.do(http.MethodPost, "/api/v1/auth/login/mfa", `{"mfaToken":"u1.abc","code":"123456"}`, "")
	if code, _ := errOf(t, rec); rec.Code != http.StatusTooManyRequests || code != "rate_limited" {
		t.Errorf("tercer intento = %d %s", rec.Code, code)
	}
	// El límite del segundo paso es aparte del de login.
	if rec := hs.do(http.MethodPost, "/api/v1/auth/login", `{"email":"ana@example.com","password":"una-contrasena-larga"}`, ""); rec.Code != http.StatusOK {
		t.Errorf("login = %d, no debe compartir contador con login/mfa", rec.Code)
	}
}

func TestMFAAccountLimitMapsTo429(t *testing.T) {
	hs := newHarness(t, 100)
	hs.svc.err = usecase.ErrMFATooManyAttempts
	rec := hs.do(http.MethodPost, "/api/v1/auth/login/mfa", `{"mfaToken":"u1.abc","code":"123456"}`, "")
	if code, _ := errOf(t, rec); rec.Code != http.StatusTooManyRequests || code != "rate_limited" || rec.Header().Get("Retry-After") != "900" {
		t.Errorf("= %d %s Retry-After=%q", rec.Code, code, rec.Header().Get("Retry-After"))
	}
}

func TestMFAEnrollmentRoutes(t *testing.T) {
	hs := newHarness(t, 100)
	authz := hs.bearer(t, "u-77", "user")
	hs.svc.enrollment = usecase.MFAEnrollment{OTPAuthURI: "otpauth://totp/VAIVEN:a@b.c?secret=ABC", ExpiresIn: 10 * time.Minute}
	hs.svc.recovery = []string{"AAAA-BBBB-CCCC-DDDD"}

	rec := hs.do(http.MethodPost, "/api/v1/me/mfa/totp", `{"password":"una-contrasena-larga"}`, authz)
	if rec.Code != http.StatusOK || hs.svc.gotUserID != "u-77" || hs.svc.gotPwd != "una-contrasena-larga" ||
		!strings.Contains(rec.Body.String(), `"otpauthUri":"otpauth://totp/VAIVEN:a@b.c?secret=ABC"`) ||
		!strings.Contains(rec.Body.String(), `"expiresIn":600`) || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("enroll = %d %s %v", rec.Code, rec.Body, rec.Header())
	}
	rec = hs.do(http.MethodPost, "/api/v1/me/mfa/totp/confirm", `{"code":"123456"}`, authz)
	if rec.Code != http.StatusOK || hs.svc.gotCode != "123456" || !strings.Contains(rec.Body.String(), `"recoveryCodes":["AAAA-BBBB-CCCC-DDDD"]`) ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("confirm = %d %s", rec.Code, rec.Body)
	}
	rec = hs.do(http.MethodDelete, "/api/v1/me/mfa/totp", `{"password":"una-contrasena-larga","code":"654321"}`, authz)
	if rec.Code != http.StatusNoContent || hs.svc.gotPwd != "una-contrasena-larga" || hs.svc.gotCode != "654321" {
		t.Fatalf("disable = %d %s", rec.Code, rec.Body)
	}
}

func TestMFAEnrollmentRoutesValidateAndAuthenticate(t *testing.T) {
	hs := newHarness(t, 100)
	authz := hs.bearer(t, "u-77", "user")
	routes := []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/me/mfa/totp", `{"password":"x"}`},
		{http.MethodPost, "/api/v1/me/mfa/totp/confirm", `{"code":"123456"}`},
		{http.MethodDelete, "/api/v1/me/mfa/totp", `{"password":"x","code":"123456"}`},
	}
	for _, r := range routes {
		if rec := hs.do(r.method, r.path, r.body, ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s sin sesión = %d", r.method, r.path, rec.Code)
		}
		if rec := hs.do(r.method, r.path, `{}`, authz); rec.Code != http.StatusBadRequest {
			t.Errorf("%s %s con cuerpo vacío = %d", r.method, r.path, rec.Code)
		}
	}
	for err, want := range map[error]int{
		domain.ErrWrongPassword:       http.StatusForbidden,
		domain.ErrMFAAlreadyEnabled:   http.StatusConflict,
		domain.ErrMFANoPending:        http.StatusConflict,
		domain.ErrInvalidMFACode:      http.StatusUnauthorized,
		domain.ErrMFADisableForbidden: http.StatusForbidden,
		domain.ErrMFAUnavailable:      http.StatusServiceUnavailable,
	} {
		hs.svc.err = err
		if rec := hs.do(http.MethodPost, "/api/v1/me/mfa/totp/confirm", `{"code":"123456"}`, authz); rec.Code != want {
			t.Errorf("%v = %d, quería %d", err, rec.Code, want)
		}
	}
}

func TestRequireRoleDemandsOTPForAdminWhenConfigured(t *testing.T) {
	j, err := security.NewJWT(testSecret, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	users := map[string]domain.User{
		"admin-mfa":   {ID: "admin-mfa", Role: domain.RoleAdmin, Status: domain.StatusActive, MFA: domain.MFA{Secret: "s", EnabledAt: &created}},
		"admin-nomfa": {ID: "admin-nomfa", Role: domain.RoleAdmin, Status: domain.StatusActive},
	}
	lookup := func(_ context.Context, id string) (domain.User, error) {
		if u, ok := users[id]; ok {
			return u, nil
		}
		return domain.User{}, domain.ErrUserNotFound
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	build := func(required bool) http.Handler {
		r := chi.NewRouter()
		r.Use(middleware.RequestID)
		r.With(Authenticate(j), RequireRole(domain.RoleAdmin, lookup, log, WithMFARequired(required))).Get("/admin", ok)
		return r
	}
	issue := func(id string, amr ...string) string {
		tok, err := j.IssueSessionAMR(id, "admin", "fam", 0, amr)
		if err != nil {
			t.Fatal(err)
		}
		return "Bearer " + tok
	}
	call := func(h http.Handler, authz string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/admin", nil)
		req.Header.Set("Authorization", authz)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	detail := func(rec *httptest.ResponseRecorder) (code, field, issue string) {
		var env struct {
			Error struct {
				Code    string `json:"code"`
				Details []struct{ Field, Issue string }
			}
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || len(env.Error.Details) != 1 {
			t.Fatalf("cuerpo = %s", rec.Body)
		}
		return env.Error.Code, env.Error.Details[0].Field, env.Error.Details[0].Issue
	}

	required := build(true)
	// Admin con factor activo y sesión solo con contraseña: debe volver a entrar con el código.
	rec := call(required, issue("admin-mfa", "pwd"))
	if code, field, iss := detail(rec); rec.Code != http.StatusForbidden || code != "forbidden" || field != "mfa" || iss != "required" {
		t.Errorf("admin enrolado sin otp = %d %s %s %s", rec.Code, code, field, iss)
	}
	// Admin sin factor: debe enrolarlo.
	rec = call(required, issue("admin-nomfa", "pwd"))
	if code, field, iss := detail(rec); rec.Code != http.StatusForbidden || code != "forbidden" || field != "mfa" || iss != "enrollment_required" {
		t.Errorf("admin sin enrolar = %d %s %s %s", rec.Code, code, field, iss)
	}
	// Un token anterior a la 019 (sin amr, firmado a mano) tampoco pasa.
	legacy, _ := j.IssueSession("admin-mfa", "admin", "fam")
	if rec := call(required, "Bearer "+legacy); rec.Code != http.StatusForbidden {
		t.Errorf("token con amr por omisión (solo pwd) = %d", rec.Code)
	}
	// Con otp pasa.
	if rec := call(required, issue("admin-mfa", "pwd", "otp")); rec.Code != http.StatusTeapot {
		t.Errorf("admin con otp = %d: %s", rec.Code, rec.Body)
	}
	// Un otp en un token de otra persona no sirve para una cuenta sin factor, pero el rol sigue siendo el de la base.
	if !strings.Contains(buf.String(), `"event":"authz.mfa_required"`) || strings.Contains(buf.String(), "Bearer") {
		t.Errorf("evento = %s", buf.String())
	}
	// Con la bandera apagada, el comportamiento es el de siempre.
	off := build(false)
	if rec := call(off, issue("admin-nomfa", "pwd")); rec.Code != http.StatusTeapot {
		t.Errorf("bandera apagada = %d", rec.Code)
	}
}

func TestRequireRoleMFADoesNotAffectUsers(t *testing.T) {
	j, _ := security.NewJWT(testSecret, 15*time.Minute)
	lookup := func(_ context.Context, id string) (domain.User, error) {
		return domain.User{ID: id, Role: domain.RoleUser, Status: domain.StatusActive}, nil
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	h := Authenticate(j)(RequireRole(domain.RoleAdmin, lookup, nil, WithMFARequired(true))(ok))
	tok, _ := j.IssueSessionAMR("u1", "user", "fam", 0, []string{"pwd", "otp"})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("una persona usuaria con otp sigue sin ser admin: %d", rec.Code)
	}
}
