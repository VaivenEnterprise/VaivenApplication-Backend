//go:build integration

package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	apihttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/contract"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/handler"
	adaptermongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/mongo"
	authmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/adapter/mongo"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/redis"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/security"
)

const (
	emailVerificationRequest = "/api/v1/auth/email-verification/request"
	emailVerificationConfirm = "/api/v1/auth/email-verification/confirm"
	passwordResetRequestPath = "/api/v1/auth/password-reset/request"
	passwordResetConfirm     = "/api/v1/auth/password-reset/confirm"
)

type emailDelivery struct {
	to      string
	purpose domain.EmailPurpose
	code    string
	link    string
}

type emailMailbox struct {
	attempts []emailDelivery
	fail     bool
}

func (m *emailMailbox) Send(_ context.Context, to string, purpose domain.EmailPurpose, code, link string) error {
	m.attempts = append(m.attempts, emailDelivery{to: to, purpose: purpose, code: code, link: link})
	if m.fail {
		return errors.New("simulated delivery failure")
	}
	return nil
}

func (m *emailMailbox) lastCode(t *testing.T, to string, purpose domain.EmailPurpose) string {
	t.Helper()
	if len(m.attempts) == 0 {
		t.Fatal("el trabajador no llamó al remitente")
	}
	last := m.attempts[len(m.attempts)-1]
	if last.to != to || last.purpose != purpose || !domain.ValidEmailCode(last.code) {
		t.Fatal("el último envío no tiene el destinatario, propósito o formato esperado")
	}
	return last.code
}

func emailRequest(h http.Handler, method, path, body, access string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Request-Id", "email-integration")
	req.Header.Set("Content-Type", "application/json")
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	return res
}

func requireEmailStatus(t *testing.T, res *httptest.ResponseRecorder, want int, code string) {
	t.Helper()
	if res.Code != want {
		t.Fatalf("estado HTTP = %d, esperado %d", res.Code, want)
	}
	if code != "" {
		var env struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &env); err != nil || env.Error.Code != code {
			t.Fatalf("código de error = %q (%v), esperado %q", env.Error.Code, err, code)
		}
	}
}

func requireEmailNoStore(t *testing.T, res *httptest.ResponseRecorder) {
	t.Helper()
	if got := res.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, esperado no-store", got)
	}
}

func TestIntegrationAccountEmail(t *testing.T) {
	ctx := context.Background()
	db := flowClient.Database("auth_email_" + bson.NewObjectID().Hex())
	t.Cleanup(func() { _ = db.Drop(context.Background()) })
	if _, err := authmongo.EnsureSchemas(ctx, db); err != nil {
		t.Fatal(err)
	}
	users, refresh := authmongo.NewUserRepo(db), authmongo.NewRefreshRepo(db)
	challenges := authmongo.NewEmailChallengeRepo(db)
	if err := adaptermongo.EnsureAll(ctx, users, refresh, challenges); err != nil {
		t.Fatal(err)
	}

	rc := newRedis(t)
	limiter, fallback := redis.NewLimiter(rc), redis.NewMemoryLimiter()
	revocations := redis.NewRevocations(rc)
	logs := &syncBuffer{}
	log := slog.New(slog.NewJSONHandler(logs, nil))
	jwt, err := security.NewJWT(randomSecret(t), 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	hasher, err := security.NewHasher(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	tx, secret := adaptermongo.NewTxRunner(db), randomSecret(t)
	now := time.Now().UTC().Truncate(time.Second)
	clock := func() time.Time { return now }
	account, err := usecase.NewService(usecase.Deps{
		Users: users, Refresh: refresh, Hasher: hasher, Access: jwt,
		NewRefresh: security.NewRefreshToken, HashRefresh: security.HashToken, RefreshTTL: 720 * time.Hour,
		Tx: tx, Revocations: revocations, Events: SlogEvents{Log: log}, Now: clock,
		EmailErasure: usecase.NewEmailErasure(challenges, secret),
	})
	if err != nil {
		t.Fatal(err)
	}
	mail := &emailMailbox{}
	email, err := usecase.NewEmailService(usecase.EmailDeps{
		Accounts: users, Challenges: challenges, Refresh: refresh, Hasher: hasher, Tx: tx,
		Sender: mail, Secret: secret, Now: clock,
	})
	if err != nil {
		t.Fatal(err)
	}

	newRouter := func(deps ModuleDeps) http.Handler {
		t.Helper()
		mod, err := NewModule(deps)
		if err != nil {
			t.Fatal(err)
		}
		return contract.Wrap(t, apihttp.NewRouter(apihttp.Deps{
			Log: log, Pinger: flowClient, Redis: rc, Meta: handler.MetaInfo{Name: "vaiven-backend"},
			Modules: []apihttp.Module{mod},
		}), "")
	}
	deps := ModuleDeps{
		Service: account, Tokens: jwt, Log: log, Limiter: limiter, LimiterFallback: fallback,
		LimitPerMinute: 100, Revocations: revocations, CredentialGeneration: users.CurrentCredentialGeneration,
	}
	disabled := newRouter(deps)
	deps.Email = email
	enabled := newRouter(deps)
	post := func(path, body, access string) *httptest.ResponseRecorder {
		return emailRequest(enabled, http.MethodPost, path, body, access)
	}
	register := func(address string) authBody {
		t.Helper()
		res := post("/api/v1/auth/register", fmt.Sprintf(regBody, address), "")
		requireEmailStatus(t, res, http.StatusCreated, "")
		var auth authBody
		if err := json.Unmarshal(res.Body.Bytes(), &auth); err != nil {
			t.Fatal(err)
		}
		return auth
	}
	deliver := func(want int) {
		t.Helper()
		if sent, err := email.ProcessEmailJobs(ctx); err != nil || sent != want {
			t.Fatalf("envíos procesados = %d (%v), esperado %d", sent, err, want)
		}
	}

	const (
		address = "email-flow@example.test"
		oldPass = "una-contrasena-larga"
		newPass = "una-contrasena-nueva"
	)
	reg := register(address)
	access := reg.Tokens.AccessToken
	loginBody := fmt.Sprintf(`{"email":%q,"password":%q}`, address, oldPass)

	// CA-01 y CA-02: se puede iniciar sesión sin verificar. La verificación se
	// refleja en el perfil privado y no altera el JSON público.
	beforeLogin := post("/api/v1/auth/login", loginBody, "")
	requireEmailStatus(t, beforeLogin, http.StatusOK, "")
	var oldSession authBody
	if err := json.Unmarshal(beforeLogin.Body.Bytes(), &oldSession); err != nil {
		t.Fatal(err)
	}
	meBefore := emailRequest(enabled, http.MethodGet, "/api/v1/me", "", access)
	requireEmailStatus(t, meBefore, http.StatusOK, "")
	if strings.Contains(meBefore.Body.String(), `"emailVerifiedAt"`) {
		t.Fatal("la cuenta recién registrada ya contiene fecha de verificación")
	}
	userPath := "/api/v1/users/" + reg.User.ID
	publicBefore := emailRequest(enabled, http.MethodGet, userPath, "", access)
	requireEmailStatus(t, publicBefore, http.StatusOK, "")
	requireEmailStatus(t, post(emailVerificationRequest, "", ""), http.StatusUnauthorized, "unauthorized")
	requestVerification := post(emailVerificationRequest, "", access)
	requireEmailStatus(t, requestVerification, http.StatusAccepted, "")
	requireEmailNoStore(t, requestVerification)
	if len(mail.attempts) != 0 {
		t.Fatal("la petición de verificación intentó enviar el correo directamente")
	}
	deliver(1)
	firstCode := mail.lastCode(t, address, domain.PurposeEmailVerification)
	resetBody := func(code string) string {
		return fmt.Sprintf(`{"email":%q,"code":%q,"newPassword":%q}`, address, code, newPass)
	}
	requireEmailStatus(t, post(passwordResetConfirm, resetBody(firstCode), ""), http.StatusBadRequest, "validation_failed")

	now = now.Add(domain.EmailCodeTTL + time.Second)
	verifyBody := func(code string) string { return fmt.Sprintf(`{"code":%q}`, code) }
	requireEmailStatus(t, post(emailVerificationConfirm, verifyBody(firstCode), access), http.StatusBadRequest, "validation_failed")
	requireEmailStatus(t, post(emailVerificationRequest, "", access), http.StatusAccepted, "")
	deliver(1)
	verificationCode := mail.lastCode(t, address, domain.PurposeEmailVerification)
	confirmVerification := post(emailVerificationConfirm, verifyBody(verificationCode), access)
	requireEmailStatus(t, confirmVerification, http.StatusNoContent, "")
	requireEmailNoStore(t, confirmVerification)
	requireEmailStatus(t, post(emailVerificationConfirm, verifyBody(verificationCode), access), http.StatusBadRequest, "validation_failed")
	me := emailRequest(enabled, http.MethodGet, "/api/v1/me", "", access)
	requireEmailStatus(t, me, http.StatusOK, "")
	var profile struct {
		EmailVerifiedAt time.Time `json:"emailVerifiedAt"`
	}
	if err := json.Unmarshal(me.Body.Bytes(), &profile); err != nil || !profile.EmailVerifiedAt.Equal(now) || profile.EmailVerifiedAt.Location() != time.UTC {
		t.Fatalf("fecha de verificación privada = %s (%v), esperada %s en UTC", profile.EmailVerifiedAt, err, now)
	}
	publicAfter := emailRequest(enabled, http.MethodGet, userPath, "", access)
	requireEmailStatus(t, publicAfter, http.StatusOK, "")
	if publicAfter.Body.String() != publicBefore.Body.String() || strings.Contains(publicAfter.Body.String(), `"emailVerifiedAt"`) {
		t.Fatal("verificar el correo alteró la vista pública")
	}

	// CA-03 y CA-06: los cuatro correos reciben la misma respuesta antes
	// de que el trabajador determine la elegibilidad. Un error de envío
	// deja disponible un reenvío al cabo del intervalo permitido.
	const (
		unknownAddress = "email-unknown@example.test"
		adminAddress   = "email-admin@example.test"
		deletedAddress = "email-deleted@example.test"
	)
	admin := register(adminAddress)
	adminID, err := bson.ObjectIDFromHex(admin.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	if update, err := db.Collection(authmongo.UsersCollection).UpdateByID(ctx, adminID, bson.M{"$set": bson.M{"role": domain.RoleAdmin}}); err != nil || update.ModifiedCount != 1 {
		t.Fatalf("preparar cuenta administradora: %v", err)
	}
	deleted := register(deletedAddress)
	requireEmailStatus(t, emailRequest(enabled, http.MethodDelete, "/api/v1/me", fmt.Sprintf(`{"password":%q}`, oldPass), deleted.Tokens.AccessToken), http.StatusNoContent, "")
	deletedUser, err := users.ByID(ctx, deleted.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	resetRequest := func(to string) *httptest.ResponseRecorder {
		return post(passwordResetRequestPath, fmt.Sprintf(`{"email":%q}`, to), "")
	}
	beforeAttempts := len(mail.attempts)
	accepted := resetRequest(address)
	requireEmailStatus(t, accepted, http.StatusAccepted, "")
	requireEmailNoStore(t, accepted)
	if accepted.Body.Len() != 0 {
		t.Fatal("la solicitud de recuperación devolvió un cuerpo")
	}
	for _, to := range []string{unknownAddress, adminAddress, deletedUser.Email} {
		res := resetRequest(to)
		requireEmailStatus(t, res, http.StatusAccepted, "")
		if res.Body.String() != accepted.Body.String() {
			t.Fatal("la respuesta de solicitud cambia con la elegibilidad de la cuenta")
		}
	}
	if len(mail.attempts) != beforeAttempts {
		t.Fatal("la solicitud de recuperación intentó enviar un correo directamente")
	}
	mail.fail = true
	if sent, err := email.ProcessEmailJobs(ctx); err == nil || sent != 0 {
		t.Fatalf("envíos con fallo SMTP = %d, se esperaba 0 y error", sent)
	}
	if len(mail.attempts) != beforeAttempts+1 {
		t.Fatal("solo la cuenta activa elegible debe producir un intento de envío")
	}
	failedCode := mail.lastCode(t, address, domain.PurposePasswordReset)
	mail.fail = false
	now = now.Add(40 * time.Second)
	deliver(1)
	if retryCode := mail.lastCode(t, address, domain.PurposePasswordReset); retryCode != failedCode {
		t.Fatal("el reintento de entrega cambió el código")
	}
	now = now.Add(domain.EmailResendInterval)
	resent := resetRequest(address)
	requireEmailStatus(t, resent, http.StatusAccepted, "")
	if resent.Body.String() != accepted.Body.String() {
		t.Fatal("un error anterior de envío cambió la respuesta de solicitud")
	}
	deliver(1)
	code := mail.lastCode(t, address, domain.PurposePasswordReset)
	if failedCode != code {
		requireEmailStatus(t, post(passwordResetConfirm, resetBody(failedCode), ""), http.StatusBadRequest, "validation_failed")
	}

	// CA-04 y CA-05: una confirmación simultánea gana. Se invalidan las dos
	// sesiones previas incluso en una instancia con el envío deshabilitado.
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	for range cap(results) {
		go func() {
			<-start
			results <- post(passwordResetConfirm, resetBody(code), "")
		}()
	}
	close(start)
	first, second := <-results, <-results
	if second.Code == http.StatusNoContent {
		first, second = second, first
	}
	requireEmailStatus(t, first, http.StatusNoContent, "")
	requireEmailNoStore(t, first)
	requireEmailStatus(t, second, http.StatusBadRequest, "validation_failed")
	if first.Body.Len() != 0 {
		t.Fatal("el restablecimiento devolvió un cuerpo")
	}
	requireEmailStatus(t, post(passwordResetConfirm, resetBody(code), ""), http.StatusBadRequest, "validation_failed")
	for _, previous := range []authBody{reg, oldSession} {
		requireEmailStatus(t, emailRequest(disabled, http.MethodGet, "/api/v1/me", "", previous.Tokens.AccessToken), http.StatusUnauthorized, "unauthorized")
		body := fmt.Sprintf(`{"refreshToken":%q}`, previous.Tokens.RefreshToken)
		requireEmailStatus(t, emailRequest(disabled, http.MethodPost, "/api/v1/auth/refresh", body, ""), http.StatusUnauthorized, "unauthorized")
	}
	requireEmailStatus(t, post("/api/v1/auth/login", loginBody, ""), http.StatusUnauthorized, "unauthorized")

	// CA-06: el límite de identidad en Redis produce el mismo error para
	// una cuenta conocida y una desconocida.
	for _, tc := range []struct {
		address string
		used    int
	}{
		{address, 2},
		{unknownAddress, 1},
	} {
		for range emailIdentityRequests - tc.used {
			requireEmailStatus(t, resetRequest(tc.address), http.StatusAccepted, "")
		}
	}
	knownLimited := resetRequest(address)
	requireEmailStatus(t, knownLimited, http.StatusTooManyRequests, "rate_limited")
	unknownLimited := resetRequest(unknownAddress)
	requireEmailStatus(t, unknownLimited, http.StatusTooManyRequests, "rate_limited")
	requireEmailNoStore(t, knownLimited)
	if knownLimited.Body.String() != unknownLimited.Body.String() || knownLimited.Header().Get("Retry-After") == "" ||
		knownLimited.Header().Get("Retry-After") != unknownLimited.Header().Get("Retry-After") {
		t.Fatal("el límite de recuperación revela la elegibilidad de la cuenta")
	}

	// CA-07: sin SMTP, el acceso normal sigue activo. Solo los cuatro
	// endpoints de correo anuncian que el servicio está deshabilitado.
	loginBody = fmt.Sprintf(`{"email":%q,"password":%q}`, address, newPass)
	signIn := emailRequest(disabled, http.MethodPost, "/api/v1/auth/login", loginBody, "")
	requireEmailStatus(t, signIn, http.StatusOK, "")
	var newSession authBody
	if err := json.Unmarshal(signIn.Body.Bytes(), &newSession); err != nil {
		t.Fatal(err)
	}
	access = newSession.Tokens.AccessToken
	requireEmailStatus(t, emailRequest(disabled, http.MethodGet, "/api/v1/me", "", access), http.StatusOK, "")
	for _, tc := range []struct{ path, body, token string }{
		{emailVerificationRequest, "", access},
		{emailVerificationConfirm, verifyBody(verificationCode), access},
		{passwordResetRequestPath, fmt.Sprintf(`{"email":%q}`, address), ""},
		{passwordResetConfirm, resetBody(code), ""},
	} {
		res := emailRequest(disabled, http.MethodPost, tc.path, tc.body, tc.token)
		requireEmailStatus(t, res, http.StatusServiceUnavailable, "service_unavailable")
		requireEmailNoStore(t, res)
	}
	logged := logs.String()
	for _, sensitive := range []string{
		address, adminAddress, unknownAddress, oldPass, newPass,
		firstCode, verificationCode, code, reg.Tokens.AccessToken, reg.Tokens.RefreshToken,
	} {
		if strings.Contains(logged, sensitive) {
			t.Fatal("los registros de correo exponen un dato confidencial")
		}
	}
}
