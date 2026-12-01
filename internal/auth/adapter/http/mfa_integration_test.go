//go:build integration

package http

import (
	"context"
	"encoding/base32"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/bson"
	drv "go.mongodb.org/mongo-driver/v2/mongo"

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

// Spec 019: flujo completo del segundo factor con MongoDB real (el
// $jsonSchema de users y de refresh_tokens se aplica y rechaza escrituras
// inválidas), argon2id, JWT y el router de la API; cada respuesta se valida
// contra el contrato.

const (
	mfaTestJWTSecret = "clave-de-prueba-clave-de-prueba-0000"
	mfaTestKey       = "llave-mfa-de-prueba-llave-mfa-de-prueba-1"
	mfaPassword      = "una-contrasena-larga"
)

type mfaAPI struct {
	*api
	db    *drv.Database
	users *authmongo.UserRepo
	jwt   *security.JWT
	clock *testClock
	hash  *security.Hasher
}

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// mfaAdminProbe es una ruta /admin de prueba con RequireRole real.
type mfaAdminProbe struct {
	auth     func(http.Handler) http.Handler
	lookup   UserLookup
	required bool
}

func (mfaAdminProbe) Name() string { return "mfa-admin-probe" }

func (p mfaAdminProbe) Register(r chi.Router) {
	r.With(p.auth, RequireRole(domain.RoleAdmin, p.lookup, nil, WithMFARequired(p.required))).
		Get("/admin/probe", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
}

// newMFAAPI arma la API con el segundo factor y un reloj controlable para los
// pasos TOTP (el JWT y MongoDB usan el reloj real).
func newMFAAPI(t *testing.T, adminRequired bool, attemptsPerAccount int) *mfaAPI {
	t.Helper()
	ctx := context.Background()
	db := flowClient.Database(fmt.Sprintf("mfa_it_%d", time.Now().UnixNano()))
	t.Cleanup(func() { _ = db.Drop(context.Background()) })
	if _, err := authmongo.EnsureSchemas(ctx, db); err != nil {
		t.Fatal(err)
	}
	users, refresh := authmongo.NewUserRepo(db), authmongo.NewRefreshRepo(db)
	if err := adaptermongo.EnsureAll(ctx, users, refresh); err != nil {
		t.Fatal(err)
	}
	jwt, err := security.NewJWT(mfaTestJWTSecret, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	hasher, err := security.NewHasher(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	cipher, err := security.NewMFACipher(mfaTestKey, "")
	if err != nil {
		t.Fatal(err)
	}
	clock := &testClock{t: time.Now().UTC().Truncate(time.Second)}
	limiter := redis.NewMemoryLimiter()
	svc, err := usecase.NewService(usecase.Deps{
		Users: users, Refresh: refresh, Hasher: hasher, Access: jwt,
		NewRefresh: security.NewRefreshToken, HashRefresh: security.HashToken, RefreshTTL: 720 * time.Hour,
		Now: clock.now, MFA: users, Cipher: cipher, AdminMFARequired: adminRequired,
		Limiter: limiter, MFAAttemptsPerAccount: attemptsPerAccount,
	})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mod, err := NewModule(ModuleDeps{Service: svc, Tokens: jwt, Log: log, Limiter: limiter, LimitPerMinute: 1000})
	if err != nil {
		t.Fatal(err)
	}
	router := apihttp.NewRouter(apihttp.Deps{
		Log: log, Pinger: flowClient, Meta: handler.MetaInfo{Name: "vaiven-backend"},
		Limiter: limiter, LimiterFallback: redis.NewMemoryLimiter(),
		Modules: []apihttp.Module{mod, mfaAdminProbe{auth: mod.Authenticate(), lookup: users.ByID, required: adminRequired}},
	})
	srv := httptest.NewServer(contract.Wrap(t, router, "", "/api/v1/admin/probe"))
	t.Cleanup(srv.Close)
	return &mfaAPI{api: &api{t: t, srv: srv}, db: db, users: users, jwt: jwt, clock: clock, hash: hasher}
}

type mfaLogin struct {
	MFARequired bool   `json:"mfaRequired"`
	MFAToken    string `json:"mfaToken"`
	ExpiresIn   int    `json:"expiresIn"`
	authBody
}

func (a *mfaAPI) register(email string) authBody {
	a.t.Helper()
	var reg authBody
	if st, code := a.call(http.MethodPost, "/api/v1/auth/register", fmt.Sprintf(regBody, email), "", &reg); st != http.StatusCreated {
		a.t.Fatalf("registro = %d %s", st, code)
	}
	return reg
}

func (a *mfaAPI) login(email string) (int, mfaLogin) {
	a.t.Helper()
	var out mfaLogin
	st, _ := a.call(http.MethodPost, "/api/v1/auth/login", fmt.Sprintf(`{"email":%q,"password":%q}`, email, mfaPassword), "", &out)
	return st, out
}

func (a *mfaAPI) loginMFA(token, code string) (int, string, mfaLogin) {
	a.t.Helper()
	var out mfaLogin
	st, errCode := a.call(http.MethodPost, "/api/v1/auth/login/mfa", fmt.Sprintf(`{"mfaToken":%q,"code":%q}`, token, code), "", &out)
	return st, errCode, out
}

// enroll activa el factor con la sesión dada y devuelve el secreto y los códigos de recuperación.
func (a *mfaAPI) enroll(access string) ([]byte, []string) {
	a.t.Helper()
	var enr struct {
		OTPAuthURI string `json:"otpauthUri"`
		ExpiresIn  int    `json:"expiresIn"`
	}
	if st, code := a.call(http.MethodPost, "/api/v1/me/mfa/totp", fmt.Sprintf(`{"password":%q}`, mfaPassword), access, &enr); st != http.StatusOK {
		a.t.Fatalf("enrolar = %d %s", st, code)
	}
	u, err := url.Parse(enr.OTPAuthURI)
	if err != nil || u.Scheme != "otpauth" || enr.ExpiresIn != 600 {
		a.t.Fatalf("URI = %q %v", enr.OTPAuthURI, err)
	}
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(u.Query().Get("secret"))
	if err != nil {
		a.t.Fatal(err)
	}
	var conf struct {
		RecoveryCodes []string `json:"recoveryCodes"`
	}
	if st, code := a.call(http.MethodPost, "/api/v1/me/mfa/totp/confirm", fmt.Sprintf(`{"code":%q}`, a.code(secret)), access, &conf); st != http.StatusOK {
		a.t.Fatalf("confirmar = %d %s", st, code)
	}
	if len(conf.RecoveryCodes) != domain.RecoveryCodeCount {
		a.t.Fatalf("códigos de recuperación = %d", len(conf.RecoveryCodes))
	}
	return secret, conf.RecoveryCodes
}

func (a *mfaAPI) code(secret []byte) string {
	return domain.TOTPCode(secret, domain.TOTPStep(a.clock.now()))
}

// rawUser devuelve el documento tal como está guardado.
func (a *mfaAPI) rawUser(email string) bson.Raw {
	a.t.Helper()
	var doc bson.Raw
	if err := a.db.Collection("users").FindOne(context.Background(), bson.M{"email": email}).Decode(&doc); err != nil {
		a.t.Fatal(err)
	}
	return doc
}

func (a *mfaAPI) amrOf(access string) []string {
	a.t.Helper()
	c, err := a.jwt.Parse(access)
	if err != nil {
		a.t.Fatal(err)
	}
	return c.AMR
}

func TestIntegrationMFAFullFlow(t *testing.T) {
	a := newMFAAPI(t, false, 100)
	reg := a.register("ana@example.com")
	if got := a.amrOf(reg.Tokens.AccessToken); len(got) != 1 || got[0] != "pwd" {
		t.Fatalf("amr del registro = %v", got)
	}

	// Sin factor, el login sigue igual.
	if st, l := a.login("ana@example.com"); st != http.StatusOK || l.MFARequired || l.Tokens.AccessToken == "" {
		t.Fatalf("login sin factor = %d %+v", st, l)
	}

	secret, _ := a.enroll(reg.Tokens.AccessToken)
	var me struct {
		MFAEnabled bool `json:"mfaEnabled"`
	}
	if st, _ := a.call(http.MethodGet, "/api/v1/me", "", reg.Tokens.AccessToken, &me); st != http.StatusOK || !me.MFAEnabled {
		t.Fatalf("/me = %d %+v", st, me)
	}

	// Primer paso: sin sesión.
	st, l := a.login("ana@example.com")
	if st != http.StatusOK || !l.MFARequired || l.MFAToken == "" || l.ExpiresIn != 300 || l.Tokens.AccessToken != "" || l.User.ID != "" {
		t.Fatalf("login con factor = %d %+v", st, l)
	}
	// Código malo, luego bueno (el paso de la confirmación ya se usó: avanza el reloj).
	a.clock.advance(domain.TOTPPeriod)
	if st, code, _ := a.loginMFA(l.MFAToken, "000000"); st != http.StatusUnauthorized || code != "unauthorized" {
		t.Fatalf("código incorrecto = %d %s", st, code)
	}
	st, _, out := a.loginMFA(l.MFAToken, a.code(secret))
	if st != http.StatusOK || out.Tokens.AccessToken == "" || out.Tokens.RefreshToken == "" || out.User.Email != "ana@example.com" {
		t.Fatalf("segundo paso = %d %+v", st, out)
	}
	if got := a.amrOf(out.Tokens.AccessToken); len(got) != 2 || got[0] != "pwd" || got[1] != "otp" {
		t.Errorf("amr de la sesión = %v", got)
	}
	// La sesión funciona y el refresh conserva otp.
	if st, _ := a.call(http.MethodGet, "/api/v1/me", "", out.Tokens.AccessToken, nil); st != http.StatusOK {
		t.Errorf("/me con la sesión MFA = %d", st)
	}
	var ref struct {
		Tokens struct {
			AccessToken string `json:"accessToken"`
		} `json:"tokens"`
	}
	if st, _ := a.call(http.MethodPost, "/api/v1/auth/refresh", `{"refreshToken":"`+out.Tokens.RefreshToken+`"}`, "", &ref); st != http.StatusOK {
		t.Fatalf("refresh = %d", st)
	}
	if got := a.amrOf(ref.Tokens.AccessToken); len(got) != 2 || got[1] != "otp" {
		t.Errorf("amr tras refresh = %v", got)
	}
	// El mfaToken es de un solo uso.
	if st, code, _ := a.loginMFA(l.MFAToken, a.code(secret)); st != http.StatusUnauthorized || code != "unauthorized" {
		t.Errorf("reutilizar el mfaToken = %d %s", st, code)
	}

	// El secreto va cifrado y no hay nulls (verify-no-nulls).
	doc := a.rawUser("ana@example.com")
	enc, ok := doc.Lookup("mfa", "secret").StringValueOK()
	if !ok || doc.Lookup("mfa", "lastStep").Type != bson.TypeInt64 {
		t.Fatalf("mfa guardado = %v", doc.Lookup("mfa"))
	}
	if strings.Contains(enc, base32.StdEncoding.EncodeToString(secret)) || !strings.HasPrefix(enc, "v1:") {
		t.Errorf("el secreto no está cifrado: %q", enc)
	}
	assertNoNulls(t, "users", doc)
}

// assertNoNulls falla si algún campo del documento, a cualquier profundidad, es null.
func assertNoNulls(t *testing.T, path string, doc bson.Raw) {
	t.Helper()
	elems, err := doc.Elements()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range elems {
		checkNoNull(t, path+"."+e.Key(), e.Value())
	}
}

func checkNoNull(t *testing.T, path string, v bson.RawValue) {
	t.Helper()
	switch v.Type {
	case bson.TypeNull:
		t.Errorf("campo null en %s", path)
	case bson.TypeEmbeddedDocument:
		assertNoNulls(t, path, v.Document())
	case bson.TypeArray:
		vals, err := v.Array().Values()
		if err != nil {
			t.Fatal(err)
		}
		for i, e := range vals {
			checkNoNull(t, fmt.Sprintf("%s[%d]", path, i), e)
		}
	}
}

func TestIntegrationMFAReplayAndConcurrency(t *testing.T) {
	a := newMFAAPI(t, false, 1000)
	reg := a.register("beto@example.com")
	secret, _ := a.enroll(reg.Tokens.AccessToken)
	a.clock.advance(domain.TOTPPeriod)
	code := a.code(secret)

	// Los desafíos que conserva la cuenta y el mismo código a la vez: solo uno
	// entra (anti-replay atómico en MongoDB).
	const n = domain.MFAMaxChallenges
	tokens := make([]string, n)
	for i := range tokens {
		st, l := a.login("beto@example.com")
		if st != http.StatusOK || !l.MFARequired {
			t.Fatalf("login %d = %d", i, st)
		}
		tokens[i] = l.MFAToken
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for _, tok := range tokens {
		wg.Add(1)
		go func(tok string) {
			defer wg.Done()
			if st, _, _ := a.loginMFA(tok, code); st == http.StatusOK {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}(tok)
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("%d sesiones con el mismo código simultáneo, quería 1", wins)
	}
	// Y luego, secuencial: el mismo código sigue rechazado dentro de su ventana.
	st, l := a.login("beto@example.com")
	if st != http.StatusOK {
		t.Fatalf("login = %d", st)
	}
	if st, code2, _ := a.loginMFA(l.MFAToken, code); st != http.StatusUnauthorized || code2 != "unauthorized" {
		t.Errorf("replay = %d %s", st, code2)
	}
	// Un código de ±2 pasos se rechaza; el del paso siguiente (+1) entra.
	if st, _, _ := a.loginMFA(l.MFAToken, domain.TOTPCode(secret, domain.TOTPStep(a.clock.now())+2)); st != http.StatusUnauthorized {
		t.Errorf("código a +2 pasos = %d", st)
	}
	if st, _, _ := a.loginMFA(l.MFAToken, domain.TOTPCode(secret, domain.TOTPStep(a.clock.now())+1)); st != http.StatusOK {
		t.Errorf("código a +1 paso = %d", st)
	}
}

func TestIntegrationMFARecoveryCodes(t *testing.T) {
	a := newMFAAPI(t, false, 1000)
	reg := a.register("carla@example.com")
	_, codes := a.enroll(reg.Tokens.AccessToken)

	_, l := a.login("carla@example.com")
	if st, code, out := a.loginMFA(l.MFAToken, strings.ToLower(codes[0])); st != http.StatusOK || out.Tokens.AccessToken == "" {
		t.Fatalf("código de recuperación = %d %s", st, code)
	}
	_, l = a.login("carla@example.com")
	if st, _, _ := a.loginMFA(l.MFAToken, codes[0]); st != http.StatusUnauthorized {
		t.Errorf("el código de recuperación se usó dos veces: %d", st)
	}
	if st, _, _ := a.loginMFA(l.MFAToken, codes[1]); st != http.StatusOK {
		t.Errorf("otro código de recuperación = %d", st)
	}
	// El hash nunca sale de la base y quedan 8.
	doc := a.rawUser("carla@example.com")
	hashes, err := doc.Lookup("mfa", "recovery").Array().Values()
	if err != nil || len(hashes) != domain.RecoveryCodeCount-2 {
		t.Errorf("hashes restantes = %d (%v)", len(hashes), err)
	}
	for _, h := range hashes {
		for _, c := range codes {
			if strings.Contains(h.String(), strings.ReplaceAll(c, "-", "")) {
				t.Fatal("hay un código de recuperación en claro en la base")
			}
		}
	}
}

func TestIntegrationMFARateLimitAndChallengeExhaustion(t *testing.T) {
	a := newMFAAPI(t, false, 6)
	reg := a.register("dani@example.com")
	secret, _ := a.enroll(reg.Tokens.AccessToken) // 2 intentos de la cuenta (enrolar y confirmar)
	a.clock.advance(domain.TOTPPeriod)

	_, l := a.login("dani@example.com")
	for i := 0; i < 4; i++ { // intentos 3 a 6 de la cuenta
		if st, code, _ := a.loginMFA(l.MFAToken, "000000"); st != http.StatusUnauthorized || code != "unauthorized" {
			t.Fatalf("intento %d = %d %s", i, st, code)
		}
	}
	// Séptimo intento de la cuenta: 429 aunque el código sea el correcto.
	st, code, _ := a.loginMFA(l.MFAToken, a.code(secret))
	if st != http.StatusTooManyRequests || code != "rate_limited" {
		t.Fatalf("pasado el límite = %d %s", st, code)
	}
}

func TestIntegrationMFAChallengeConsumedAfterFiveFailures(t *testing.T) {
	a := newMFAAPI(t, false, 1000)
	reg := a.register("eli@example.com")
	secret, _ := a.enroll(reg.Tokens.AccessToken)
	a.clock.advance(domain.TOTPPeriod)
	_, l := a.login("eli@example.com")
	for i := 0; i < domain.MFAMaxChallengeAttempts; i++ {
		if st, _, _ := a.loginMFA(l.MFAToken, "111111"); st != http.StatusUnauthorized {
			t.Fatalf("intento %d = %d", i, st)
		}
	}
	if st, _, _ := a.loginMFA(l.MFAToken, a.code(secret)); st != http.StatusUnauthorized {
		t.Errorf("tras agotar los intentos, el código correcto no debe abrir sesión: %d", st)
	}
	doc := a.rawUser("eli@example.com")
	if ch, err := doc.Lookup("mfa", "challenges").Array().Values(); err != nil || len(ch) != 0 {
		t.Errorf("desafíos restantes = %d (%v)", len(ch), err)
	}
}

func TestIntegrationMFAExpiredChallenge(t *testing.T) {
	a := newMFAAPI(t, false, 1000)
	reg := a.register("fer@example.com")
	secret, _ := a.enroll(reg.Tokens.AccessToken)
	_, l := a.login("fer@example.com")
	a.clock.advance(domain.MFAChallengeTTL + time.Second)
	if st, _, _ := a.loginMFA(l.MFAToken, a.code(secret)); st != http.StatusUnauthorized {
		t.Errorf("mfaToken vencido = %d", st)
	}
}

func TestIntegrationAdminRequiresSecondFactor(t *testing.T) {
	a := newMFAAPI(t, true, 1000)
	ctx := context.Background()
	hash, err := a.hash.Hash(ctx, mfaPassword)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := a.users.Create(ctx, domain.User{
		Email: "admin@example.com", PasswordHash: hash, DisplayName: "Admin", Role: domain.RoleAdmin,
		Status: domain.StatusActive, AcceptedTermsAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Admin sin MFA: entra (login de un paso) pero /admin responde 403 y debe enrolarse.
	st, l := a.login("admin@example.com")
	if st != http.StatusOK || l.Tokens.AccessToken == "" {
		t.Fatalf("login admin = %d %+v", st, l)
	}
	assertMFADenied(t, a, l.Tokens.AccessToken, "enrollment_required")

	// 2. Puede enrolarse con esa sesión; la sesión vieja sigue sin pasar.
	secret, _ := a.enroll(l.Tokens.AccessToken)
	assertMFADenied(t, a, l.Tokens.AccessToken, "required")

	// 3. No puede desactivarlo (RF-07).
	a.clock.advance(domain.TOTPPeriod)
	if st, code := a.call(http.MethodDelete, "/api/v1/me/mfa/totp", fmt.Sprintf(`{"password":%q,"code":%q}`, mfaPassword, a.code(secret)), l.Tokens.AccessToken, nil); st != http.StatusForbidden || code != "forbidden" {
		t.Errorf("admin desactivando el factor = %d %s", st, code)
	}

	// 4. Con el segundo paso, /admin abre.
	st, l2 := a.login("admin@example.com")
	if st != http.StatusOK || !l2.MFARequired {
		t.Fatalf("login admin con factor = %d %+v", st, l2)
	}
	a.clock.advance(domain.TOTPPeriod)
	st, _, out := a.loginMFA(l2.MFAToken, a.code(secret))
	if st != http.StatusOK {
		t.Fatalf("segundo paso admin = %d", st)
	}
	if st, code := a.call(http.MethodGet, "/api/v1/admin/probe", "", out.Tokens.AccessToken, nil); st != http.StatusNoContent {
		t.Errorf("/admin con otp = %d %s", st, code)
	}
	// El refresh de esa sesión conserva el acceso.
	var ref struct {
		Tokens struct {
			AccessToken string `json:"accessToken"`
		} `json:"tokens"`
	}
	if st, _ := a.call(http.MethodPost, "/api/v1/auth/refresh", `{"refreshToken":"`+out.Tokens.RefreshToken+`"}`, "", &ref); st != http.StatusOK {
		t.Fatalf("refresh = %d", st)
	}
	if st, _ := a.call(http.MethodGet, "/api/v1/admin/probe", "", ref.Tokens.AccessToken, nil); st != http.StatusNoContent {
		t.Errorf("/admin tras refresh = %d", st)
	}
}

func assertMFADenied(t *testing.T, a *mfaAPI, access, issue string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, a.srv.URL+"/api/v1/admin/probe", nil)
	req.Header.Set("Authorization", "Bearer "+access)
	res, err := a.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusForbidden || !strings.Contains(string(raw), `"code":"forbidden"`) ||
		!strings.Contains(string(raw), `"field":"mfa"`) || !strings.Contains(string(raw), `"issue":"`+issue+`"`) {
		t.Fatalf("/admin = %d %s, quería 403 forbidden mfa/%s", res.StatusCode, raw, issue)
	}
}

func TestIntegrationMFADisableAndWrongInputs(t *testing.T) {
	a := newMFAAPI(t, false, 1000)
	reg := a.register("gus@example.com")
	// Enrolar con la contraseña mala: 403 y nada guardado.
	if st, code := a.call(http.MethodPost, "/api/v1/me/mfa/totp", `{"password":"mala-contrasena"}`, reg.Tokens.AccessToken, nil); st != http.StatusForbidden || code != "forbidden" {
		t.Fatalf("enrolar con contraseña mala = %d %s", st, code)
	}
	if v := a.rawUser("gus@example.com").Lookup("mfa"); v.Type != 0 {
		t.Errorf("se guardó mfa sin contraseña correcta: %v", v)
	}
	// Confirmar sin enrolar: 409.
	if st, code := a.call(http.MethodPost, "/api/v1/me/mfa/totp/confirm", `{"code":"123456"}`, reg.Tokens.AccessToken, nil); st != http.StatusConflict || code != "conflict" {
		t.Errorf("confirmar sin enrolar = %d %s", st, code)
	}
	secret, codes := a.enroll(reg.Tokens.AccessToken)
	// Enrolar con el factor activo: 409.
	if st, _ := a.call(http.MethodPost, "/api/v1/me/mfa/totp", fmt.Sprintf(`{"password":%q}`, mfaPassword), reg.Tokens.AccessToken, nil); st != http.StatusConflict {
		t.Errorf("enrolar dos veces = %d", st)
	}
	a.clock.advance(domain.TOTPPeriod)
	// Código malo: 401 y sigue activo.
	if st, _ := a.call(http.MethodDelete, "/api/v1/me/mfa/totp", fmt.Sprintf(`{"password":%q,"code":"000000"}`, mfaPassword), reg.Tokens.AccessToken, nil); st != http.StatusUnauthorized {
		t.Errorf("desactivar con código malo = %d", st)
	}
	// Con un código de recuperación y la contraseña: 204 y se borra todo.
	if st, code := a.call(http.MethodDelete, "/api/v1/me/mfa/totp", fmt.Sprintf(`{"password":%q,"code":%q}`, mfaPassword, codes[0]), reg.Tokens.AccessToken, nil); st != http.StatusNoContent {
		t.Fatalf("desactivar = %d %s", st, code)
	}
	if v := a.rawUser("gus@example.com").Lookup("mfa"); v.Type != 0 {
		t.Errorf("quedó material del factor: %v", v)
	}
	if st, l := a.login("gus@example.com"); st != http.StatusOK || l.MFARequired || l.Tokens.AccessToken == "" {
		t.Errorf("login tras desactivar = %d %+v", st, l)
	}
	_ = secret
}

func TestIntegrationMFAErasedWithAccount(t *testing.T) { // spec 021 + 019
	a := newMFAAPI(t, false, 1000)
	reg := a.register("hugo@example.com")
	a.enroll(reg.Tokens.AccessToken)
	if st, code := a.call(http.MethodDelete, "/api/v1/me", fmt.Sprintf(`{"password":%q}`, mfaPassword), reg.Tokens.AccessToken, nil); st != http.StatusNoContent {
		t.Fatalf("baja = %d %s", st, code)
	}
	var doc bson.Raw
	if err := a.db.Collection("users").FindOne(context.Background(), bson.M{"_id": mustOID(t, reg.User.ID)}).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if v := doc.Lookup("mfa"); v.Type != 0 {
		t.Errorf("la baja dejó el material MFA: %v", v)
	}
	assertNoNulls(t, "users", doc)
}

func mustOID(t *testing.T, hex string) bson.ObjectID {
	t.Helper()
	id, err := bson.ObjectIDFromHex(hex)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestIntegrationMFAEnrollmentExpiresAndReplaces(t *testing.T) {
	a := newMFAAPI(t, false, 1000)
	reg := a.register("ines@example.com")
	enrollOnce := func() []byte {
		var enr struct {
			OTPAuthURI string `json:"otpauthUri"`
		}
		if st, _ := a.call(http.MethodPost, "/api/v1/me/mfa/totp", fmt.Sprintf(`{"password":%q}`, mfaPassword), reg.Tokens.AccessToken, &enr); st != http.StatusOK {
			t.Fatalf("enrolar = %d", st)
		}
		u, _ := url.Parse(enr.OTPAuthURI)
		s, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(u.Query().Get("secret"))
		return s
	}
	first := enrollOnce()
	second := enrollOnce() // reemplaza al pendiente
	if string(first) == string(second) {
		t.Fatal("dos enrolamientos con el mismo secreto")
	}
	if st, _ := a.call(http.MethodPost, "/api/v1/me/mfa/totp/confirm", fmt.Sprintf(`{"code":%q}`, a.code(first)), reg.Tokens.AccessToken, nil); st != http.StatusUnauthorized {
		t.Errorf("confirmar con el secreto reemplazado = %d", st)
	}
	a.clock.advance(domain.MFAPendingTTL + time.Second)
	if st, code := a.call(http.MethodPost, "/api/v1/me/mfa/totp/confirm", fmt.Sprintf(`{"code":%q}`, a.code(second)), reg.Tokens.AccessToken, nil); st != http.StatusConflict {
		t.Errorf("confirmar un enrolamiento vencido = %d %s", st, code)
	}
}
