//go:build integration

package http

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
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

// Spec 026 (T007): verificación de correo obligatoria de punta a punta, con
// MongoDB real, Redis real, el router completo validado contra el contrato y
// un buzón falso que guarda el enlace del correo.
func TestIntegrationMandatoryEmailVerification(t *testing.T) {
	ctx := context.Background()
	db := flowClient.Database("auth_verify_" + bson.NewObjectID().Hex())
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
	log := slog.New(slog.NewJSONHandler(&syncBuffer{}, nil))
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
	mail := &emailMailbox{}
	const linkBase = "https://api.example.test:8443"
	email, err := usecase.NewEmailService(usecase.EmailDeps{
		Accounts: users, Challenges: challenges, Refresh: refresh, Hasher: hasher, Tx: tx,
		Sender: mail, Secret: secret, Now: clock, LinkBaseURL: linkBase,
	})
	if err != nil {
		t.Fatal(err)
	}
	account, err := usecase.NewService(usecase.Deps{
		Users: users, Refresh: refresh, Hasher: hasher, Access: jwt,
		NewRefresh: security.NewRefreshToken, HashRefresh: security.HashToken, RefreshTTL: 720 * time.Hour,
		Tx: tx, Events: SlogEvents{Log: log}, Now: clock,
		VerificationRequired: true, Verifier: email,
	})
	if err != nil {
		t.Fatal(err)
	}
	mod, err := NewModule(ModuleDeps{
		Service: account, Tokens: jwt, Log: log, Limiter: redis.NewLimiter(rc), LimiterFallback: redis.NewMemoryLimiter(),
		LimitPerMinute: 100, CredentialGeneration: users.CurrentCredentialGeneration, Email: email,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := contract.Wrap(t, apihttp.NewRouter(apihttp.Deps{
		Log: log, Pinger: flowClient, Redis: rc, Meta: handler.MetaInfo{Name: "vaiven-backend"},
		Modules: []apihttp.Module{mod},
	}), "")
	post := func(path, body string) *httptest.ResponseRecorder {
		return emailRequest(h, http.MethodPost, path, body, "")
	}
	deliver := func(want int) {
		t.Helper()
		if sent, err := email.ProcessEmailJobs(ctx); err != nil || sent != want {
			t.Fatalf("envíos = %d (%v), esperado %d", sent, err, want)
		}
	}
	lastLink := func() string {
		t.Helper()
		if len(mail.attempts) == 0 {
			t.Fatal("no se envió correo")
		}
		last := mail.attempts[len(mail.attempts)-1]
		if last.purpose != domain.PurposeEmailVerification || !strings.HasPrefix(last.link, linkBase+"/api/v1/auth/email-verification/link?t=") {
			t.Fatalf("el correo no trae el enlace esperado (propósito %s)", last.purpose)
		}
		return last.link
	}
	open := func(link string) *httptest.ResponseRecorder {
		u, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		return emailRequest(h, http.MethodGet, u.RequestURI(), "", "")
	}

	const (
		address = "verifica@example.test"
		pass    = "una-contrasena-larga"
	)
	loginBody := fmt.Sprintf(`{"email":%q,"password":%q}`, address, pass)

	// CA-01: registro sin sesión y con correo.
	res := post("/api/v1/auth/register", fmt.Sprintf(regBody, address))
	requireEmailStatus(t, res, http.StatusCreated, "")
	var reg map[string]json.RawMessage
	if err := json.Unmarshal(res.Body.Bytes(), &reg); err != nil {
		t.Fatal(err)
	}
	if string(reg["verificationRequired"]) != "true" || reg["tokens"] != nil {
		t.Fatalf("registro = %s", res.Body.String())
	}
	deliver(1)
	firstLink := lastLink()

	// CA-02: login sin verificar = 403 y se reenvía (tras el enfriamiento).
	res = post("/api/v1/auth/login", loginBody)
	requireEmailStatus(t, res, http.StatusForbidden, "forbidden")
	if !strings.Contains(res.Body.String(), "email_not_verified") || strings.Contains(res.Body.String(), address) {
		t.Fatalf("403 = %s", res.Body.String())
	}
	requireEmailStatus(t, post("/api/v1/auth/login", fmt.Sprintf(`{"email":%q,"password":"otra-mala-larga"}`, address)), http.StatusUnauthorized, "unauthorized")
	now = now.Add(domain.EmailResendInterval + time.Second)
	requireEmailStatus(t, post("/api/v1/auth/login", loginBody), http.StatusForbidden, "forbidden")
	deliver(1)
	link := lastLink()
	if link == firstLink {
		t.Fatal("el correo nuevo debe traer otro enlace")
	}

	// CA-06: reenvío uniforme.
	for _, a := range []string{"nadie@example.test", address} {
		r := post("/api/v1/auth/email-verification/resend", fmt.Sprintf(`{"email":%q}`, a))
		requireEmailStatus(t, r, http.StatusAccepted, "")
		requireEmailNoStore(t, r)
	}

	// CA-04: el enlace anterior ya no sirve.
	res = open(firstLink)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Este enlace ya no sirve") {
		t.Fatalf("enlace viejo = %d %s", res.Code, res.Body.String())
	}

	// CA-03: el enlace vigente verifica y lleva a la app; después se entra.
	res = open(link)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Tu correo está verificado") ||
		res.Header().Get("Refresh") != "1; url=vaiven://login?verified=1" || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("enlace = %d %v %s", res.Code, res.Header(), res.Body.String())
	}
	if res = open(link); !strings.Contains(res.Body.String(), "Este enlace ya no sirve") {
		t.Fatal("el enlace es de un solo uso")
	}
	res = post("/api/v1/auth/login", loginBody)
	requireEmailStatus(t, res, http.StatusOK, "")
	var session authBody
	if err := json.Unmarshal(res.Body.Bytes(), &session); err != nil || session.Tokens.AccessToken == "" {
		t.Fatalf("login verificado = %s", res.Body.String())
	}
	u, err := users.ByEmail(ctx, address)
	if err != nil || !u.EmailVerified() {
		t.Fatalf("cuenta = %+v, %v", u, err)
	}

	// Enlace alterado.
	if res = open(linkBase + "/api/v1/auth/email-verification/link?t=a.b.c"); !strings.Contains(res.Body.String(), "Este enlace ya no sirve") {
		t.Fatal("un enlace alterado no sirve")
	}
}
