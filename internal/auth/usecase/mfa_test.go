package usecase

import (
	"context"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

// Spec 019: segundo factor TOTP.

// fakeCipher "cifra" de forma reversible y ligada a la cuenta.
type fakeCipher struct{}

func (fakeCipher) Encrypt(plain []byte, aad string) (string, error) {
	return "enc:" + aad + ":" + hex.EncodeToString(plain), nil
}

func (fakeCipher) Decrypt(text, aad string) ([]byte, error) {
	rest, ok := strings.CutPrefix(text, "enc:"+aad+":")
	if !ok {
		return nil, errors.New("cifrado ajeno")
	}
	return hex.DecodeString(rest)
}

// fakeMFA implementa MFAStore sobre fakeUsers con la misma semántica atómica
// del repositorio de MongoDB.
type fakeMFA struct {
	u        *fakeUsers
	recovery map[string][]string
}

func newFakeMFA(u *fakeUsers) *fakeMFA { return &fakeMFA{u: u, recovery: map[string][]string{}} }

func (f *fakeMFA) with(id string, fn func(*domain.User) bool) bool {
	f.u.mu.Lock()
	defer f.u.mu.Unlock()
	u, ok := f.u.byID[id]
	if !ok || !u.IsActive() {
		return false
	}
	if !fn(&u) {
		return false
	}
	f.u.byID[id] = u
	return true
}

func (f *fakeMFA) SetPendingMFA(_ context.Context, id, enc string, now time.Time) (bool, error) {
	return f.with(id, func(u *domain.User) bool {
		if u.MFA.EnabledAt != nil {
			return false
		}
		u.MFA.Pending, u.MFA.PendingAt = enc, &now
		return true
	}), nil
}

func (f *fakeMFA) ActivateMFA(_ context.Context, id, enc string, step int64, hashes []string, now time.Time) (bool, error) {
	ok := f.with(id, func(u *domain.User) bool {
		if u.MFA.Pending != enc || u.MFA.EnabledAt != nil {
			return false
		}
		u.MFA.Secret, u.MFA.Pending, u.MFA.PendingAt = enc, "", nil
		u.MFA.EnabledAt, u.MFA.LastStep, u.MFA.RecoveryRemaining = &now, step, len(hashes)
		return true
	})
	if ok {
		f.recovery[id] = append([]string(nil), hashes...)
	}
	return ok, nil
}

func (f *fakeMFA) AdvanceMFAStep(_ context.Context, id string, step int64) (bool, error) {
	return f.with(id, func(u *domain.User) bool {
		if u.MFA.EnabledAt == nil || u.MFA.LastStep >= step {
			return false
		}
		u.MFA.LastStep = step
		return true
	}), nil
}

func (f *fakeMFA) ConsumeRecoveryCode(_ context.Context, id, hash string) (bool, error) {
	f.u.mu.Lock()
	defer f.u.mu.Unlock()
	list := f.recovery[id]
	for i, h := range list {
		if h == hash {
			f.recovery[id] = append(list[:i:i], list[i+1:]...)
			u := f.u.byID[id]
			u.MFA.RecoveryRemaining--
			f.u.byID[id] = u
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeMFA) DisableMFA(_ context.Context, id string, _ time.Time) (bool, error) {
	ok := f.with(id, func(u *domain.User) bool {
		if u.MFA.EnabledAt == nil {
			return false
		}
		u.MFA = domain.MFA{}
		return true
	})
	delete(f.recovery, id)
	return ok, nil
}

func (f *fakeMFA) AddMFAChallenge(_ context.Context, id string, c domain.MFAChallenge, max int) error {
	f.with(id, func(u *domain.User) bool {
		ch := append(append([]domain.MFAChallenge(nil), u.MFA.Challenges...), c)
		if len(ch) > max {
			ch = ch[len(ch)-max:]
		}
		u.MFA.Challenges = ch
		return true
	})
	return nil
}

func (f *fakeMFA) ConsumeMFAChallenge(_ context.Context, id, hash string) (bool, error) {
	return f.with(id, func(u *domain.User) bool {
		for i, c := range u.MFA.Challenges {
			if c.Hash == hash {
				u.MFA.Challenges = append(append([]domain.MFAChallenge(nil), u.MFA.Challenges[:i]...), u.MFA.Challenges[i+1:]...)
				return true
			}
		}
		return false
	}), nil
}

func (f *fakeMFA) FailMFAChallenge(_ context.Context, id, hash string) error {
	f.with(id, func(u *domain.User) bool {
		ch := append([]domain.MFAChallenge(nil), u.MFA.Challenges...)
		for i := range ch {
			if ch[i].Hash == hash {
				ch[i].Attempts++
			}
		}
		u.MFA.Challenges = ch
		return true
	})
	return nil
}

// fakeLimiter permite n llamadas y luego niega.
type fakeLimiter struct {
	mu    sync.Mutex
	left  int
	calls int
	err   error
}

func (l *fakeLimiter) Allow(context.Context, string, int, time.Duration) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	if l.err != nil {
		return false, l.err
	}
	if l.left <= 0 {
		return false, nil
	}
	l.left--
	return true, nil
}

// mfaEnv es el entorno con segundo factor y una cuenta registrada.
type mfaEnv struct {
	*env
	store  *fakeMFA
	events *recordedEvents
	user   domain.User
}

func newMFAEnv(t *testing.T, mutate ...func(*Deps)) *mfaEnv {
	t.Helper()
	m := &mfaEnv{events: &recordedEvents{}}
	e := newEnv(t, append([]func(*Deps){func(d *Deps) {
		m.store = newFakeMFA(d.Users.(*fakeUsers))
		d.MFA, d.Cipher, d.Events = m.store, fakeCipher{}, m.events
	}}, mutate...)...)
	m.env = e
	m.user = e.mustRegister(t).User
	return m
}

// secretOf recupera el secreto TOTP de la URI otpauth.
func secretOf(t *testing.T, uri string) []byte {
	t.Helper()
	u, err := url.Parse(uri)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(u.Query().Get("secret"))
	if err != nil {
		t.Fatalf("secreto de la URI: %v", err)
	}
	return raw
}

// enroll activa el factor y devuelve el secreto y los códigos de recuperación.
func (m *mfaEnv) enroll(t *testing.T) ([]byte, []string) {
	t.Helper()
	ctx := context.Background()
	e, err := m.svc.EnrollMFA(ctx, m.user.ID, "una-contrasena-larga")
	if err != nil {
		t.Fatalf("EnrollMFA: %v", err)
	}
	secret := secretOf(t, e.OTPAuthURI)
	codes, err := m.svc.ConfirmMFA(ctx, m.user.ID, domain.TOTPCode(secret, domain.TOTPStep(m.now)))
	if err != nil {
		t.Fatalf("ConfirmMFA: %v", err)
	}
	return secret, codes
}

func (m *mfaEnv) code(secret []byte) string { return domain.TOTPCode(secret, domain.TOTPStep(m.now)) }

func (m *mfaEnv) login(t *testing.T) AuthResult {
	t.Helper()
	res, err := m.svc.Login(context.Background(), LoginInput{Email: "ana@example.com", Password: "una-contrasena-larga"})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	return res
}

func TestEnrollAndConfirmMFA(t *testing.T) {
	m := newMFAEnv(t)
	ctx := context.Background()

	if _, err := m.svc.EnrollMFA(ctx, m.user.ID, "mala-contrasena"); !domain.Is(err, domain.ErrWrongPassword) {
		t.Fatalf("contraseña incorrecta: %v", err)
	}
	e, err := m.svc.EnrollMFA(ctx, m.user.ID, "una-contrasena-larga")
	if err != nil {
		t.Fatal(err)
	}
	secret := secretOf(t, e.OTPAuthURI)
	if len(secret) != domain.TOTPSecretLen || !strings.HasPrefix(e.OTPAuthURI, "otpauth://totp/") || e.ExpiresIn != domain.MFAPendingTTL {
		t.Errorf("enrolamiento = %+v", e)
	}
	stored := m.users.byID[m.user.ID].MFA
	if stored.Enabled() || stored.Pending == "" || strings.Contains(stored.Pending, domain.EncodeTOTPSecret(secret)) {
		t.Errorf("estado guardado = %+v (el secreto debe ir cifrado y sin activar)", stored)
	}

	if _, err := m.svc.ConfirmMFA(ctx, m.user.ID, "000000"); !domain.Is(err, domain.ErrInvalidMFACode) {
		t.Errorf("código incorrecto: %v", err)
	}
	codes, err := m.svc.ConfirmMFA(ctx, m.user.ID, m.code(secret))
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != domain.RecoveryCodeCount {
		t.Errorf("códigos de recuperación = %d", len(codes))
	}
	got := m.users.byID[m.user.ID].MFA
	if !got.Enabled() || got.Pending != "" || got.LastStep != domain.TOTPStep(m.now) || got.RecoveryRemaining != domain.RecoveryCodeCount {
		t.Errorf("estado activado = %+v", got)
	}
	for _, c := range codes {
		for _, h := range m.store.recovery[m.user.ID] {
			if h == c || strings.Contains(h, strings.ReplaceAll(c, "-", "")) {
				t.Fatal("se guardó un código de recuperación en claro")
			}
		}
	}
	if _, err := m.svc.ConfirmMFA(ctx, m.user.ID, m.code(secret)); !domain.Is(err, domain.ErrMFAAlreadyEnabled) {
		t.Errorf("confirmar dos veces: %v", err)
	}
	if _, err := m.svc.EnrollMFA(ctx, m.user.ID, "una-contrasena-larga"); !domain.Is(err, domain.ErrMFAAlreadyEnabled) {
		t.Errorf("enrolar con el factor activo: %v", err)
	}
	if !strings.Contains(m.events.names(), "mfa.enrolled") || !strings.Contains(m.events.names(), "mfa.failed") {
		t.Errorf("eventos = %s", m.events.names())
	}
}

func TestConfirmMFAWithoutOrExpiredPending(t *testing.T) {
	m := newMFAEnv(t)
	ctx := context.Background()
	if _, err := m.svc.ConfirmMFA(ctx, m.user.ID, "123456"); !domain.Is(err, domain.ErrMFANoPending) {
		t.Errorf("sin enrolamiento: %v", err)
	}
	e, _ := m.svc.EnrollMFA(ctx, m.user.ID, "una-contrasena-larga")
	secret := secretOf(t, e.OTPAuthURI)
	m.now = m.now.Add(domain.MFAPendingTTL + time.Second)
	if _, err := m.svc.ConfirmMFA(ctx, m.user.ID, m.code(secret)); !domain.Is(err, domain.ErrMFANoPending) {
		t.Errorf("enrolamiento vencido: %v", err)
	}
}

func TestMFAUnavailableWithoutKey(t *testing.T) {
	e := newEnv(t)
	u := e.mustRegister(t).User
	ctx := context.Background()
	if _, err := e.svc.EnrollMFA(ctx, u.ID, "una-contrasena-larga"); !domain.Is(err, domain.ErrMFAUnavailable) {
		t.Errorf("EnrollMFA: %v", err)
	}
	if _, err := e.svc.LoginMFA(ctx, LoginMFAInput{Token: u.ID + ".x", Code: "123456"}); !domain.Is(err, domain.ErrMFAUnavailable) {
		t.Errorf("LoginMFA: %v", err)
	}
	// Una cuenta que ya tiene el factor no inicia sesión sin el servicio (falla cerrada).
	stored := e.users.byID[u.ID]
	now := e.now
	stored.MFA = domain.MFA{Secret: "x", EnabledAt: &now}
	e.users.byID[u.ID] = stored
	res, err := e.svc.Login(ctx, LoginInput{Email: "ana@example.com", Password: "una-contrasena-larga"})
	if !domain.Is(err, domain.ErrMFAUnavailable) || res.Tokens.AccessToken != "" {
		t.Errorf("login con factor y sin servicio: %+v, %v", res, err)
	}
}

func TestLoginWithMFAReturnsChallengeWithoutSession(t *testing.T) {
	m := newMFAEnv(t)
	secret, _ := m.enroll(t)
	before := len(m.refresh.byHash)

	res := m.login(t)
	if !res.MFARequired || res.MFAToken == "" || res.Tokens.AccessToken != "" || res.Tokens.RefreshToken != "" || res.User.ID != "" {
		t.Fatalf("login con factor = %+v (no debe haber sesión ni usuario)", res)
	}
	if len(m.refresh.byHash) != before {
		t.Error("el login con factor creó un refresh token")
	}
	if !strings.HasPrefix(res.MFAToken, m.user.ID+".") || res.MFAExpiresIn != domain.MFAChallengeTTL {
		t.Errorf("mfaToken = %q, vida %v", res.MFAToken, res.MFAExpiresIn)
	}
	for _, c := range m.users.byID[m.user.ID].MFA.Challenges {
		if strings.Contains(c.Hash, res.MFAToken) || c.Hash == res.MFAToken {
			t.Error("se guardó el mfaToken en claro")
		}
	}

	m.now = m.now.Add(domain.TOTPPeriod) // paso nuevo: el de la confirmación ya se usó
	out, err := m.svc.LoginMFA(context.Background(), LoginMFAInput{Token: res.MFAToken, Code: m.code(secret)})
	if err != nil {
		t.Fatalf("LoginMFA: %v", err)
	}
	if out.User.ID != m.user.ID || out.Tokens.AccessToken != "access:"+m.user.ID+":user:otp" || out.Tokens.RefreshToken == "" {
		t.Errorf("sesión = %+v", out)
	}
	rt, err := m.refresh.ByHash(context.Background(), "h("+out.Tokens.RefreshToken+")")
	if err != nil || !rt.MFA {
		t.Errorf("la familia de refresh debe recordar el segundo factor: %+v, %v", rt, err)
	}
	// Un solo uso.
	if _, err := m.svc.LoginMFA(context.Background(), LoginMFAInput{Token: res.MFAToken, Code: m.code(secret)}); !domain.Is(err, domain.ErrInvalidMFAToken) {
		t.Errorf("reutilizar el mfaToken: %v", err)
	}
}

func TestRefreshKeepsSecondFactor(t *testing.T) {
	m := newMFAEnv(t)
	secret, _ := m.enroll(t)
	res := m.login(t)
	m.now = m.now.Add(domain.TOTPPeriod)
	out, err := m.svc.LoginMFA(context.Background(), LoginMFAInput{Token: res.MFAToken, Code: m.code(secret)})
	if err != nil {
		t.Fatal(err)
	}
	tk, err := m.svc.Refresh(context.Background(), out.Tokens.RefreshToken)
	if err != nil || !strings.HasSuffix(tk.AccessToken, ":otp") {
		t.Fatalf("el refresh de una sesión con otp debe seguir con otp: %+v, %v", tk, err)
	}
	// Una sesión sin factor no gana otp al renovar.
	plain := m.mustRegisterOther(t)
	tk2, err := m.svc.Refresh(context.Background(), plain)
	if err != nil || strings.HasSuffix(tk2.AccessToken, ":otp") {
		t.Fatalf("una sesión solo con contraseña no debe ganar otp: %+v, %v", tk2, err)
	}
}

func (e *env) mustRegisterOther(t *testing.T) string {
	t.Helper()
	in := validRegister()
	in.Email = "otra@example.com"
	res, err := e.svc.Register(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return res.Tokens.RefreshToken
}

func TestLoginMFAReplayRejected(t *testing.T) {
	m := newMFAEnv(t)
	secret, _ := m.enroll(t)
	m.now = m.now.Add(domain.TOTPPeriod)
	code := m.code(secret)

	first := m.login(t)
	if _, err := m.svc.LoginMFA(context.Background(), LoginMFAInput{Token: first.MFAToken, Code: code}); err != nil {
		t.Fatal(err)
	}
	second := m.login(t)
	if _, err := m.svc.LoginMFA(context.Background(), LoginMFAInput{Token: second.MFAToken, Code: code}); !domain.Is(err, domain.ErrInvalidMFACode) {
		t.Fatalf("el mismo código dentro de su ventana debe rechazarse: %v", err)
	}
	var replayed bool
	for _, e := range *m.events {
		if e.Name == "mfa.failed" && e.Result == "replayed" {
			replayed = true
		}
	}
	if !replayed {
		t.Errorf("falta el evento de reutilización: %s", m.events.names())
	}
	// Con el paso siguiente sí entra.
	m.now = m.now.Add(domain.TOTPPeriod)
	if _, err := m.svc.LoginMFA(context.Background(), LoginMFAInput{Token: second.MFAToken, Code: m.code(secret)}); err != nil {
		t.Errorf("código del paso siguiente: %v", err)
	}
}

func TestLoginMFAConcurrentReplayOnlyOneWins(t *testing.T) {
	m := newMFAEnv(t, func(d *Deps) { d.Events = nil })
	secret, _ := m.enroll(t)
	m.now = m.now.Add(domain.TOTPPeriod)
	code := m.code(secret)
	const n = 8
	tokens := make([]string, n)
	for i := range tokens {
		tokens[i] = m.login(t).MFAToken
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(tok string) {
			defer wg.Done()
			if _, err := m.svc.LoginMFA(context.Background(), LoginMFAInput{Token: tok, Code: code}); err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}(tokens[i])
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("%d sesiones con el mismo código simultáneo, quería 1", wins)
	}
}

func TestLoginMFAWindowEdges(t *testing.T) {
	for _, tt := range []struct {
		delta int64
		ok    bool
	}{{-1, true}, {1, true}, {-2, false}, {2, false}} {
		m := newMFAEnv(t)
		secret, _ := m.enroll(t)
		m.now = m.now.Add(5 * domain.TOTPPeriod)
		res := m.login(t)
		code := domain.TOTPCode(secret, domain.TOTPStep(m.now)+tt.delta)
		_, err := m.svc.LoginMFA(context.Background(), LoginMFAInput{Token: res.MFAToken, Code: code})
		if (err == nil) != tt.ok {
			t.Errorf("desfase %+d: err = %v, quería ok=%v", tt.delta, err, tt.ok)
		}
	}
}

func TestLoginMFAWrongCodesConsumeChallenge(t *testing.T) {
	m := newMFAEnv(t)
	secret, _ := m.enroll(t)
	m.now = m.now.Add(domain.TOTPPeriod)
	res := m.login(t)
	ctx := context.Background()
	for i := 0; i < domain.MFAMaxChallengeAttempts; i++ {
		if _, err := m.svc.LoginMFA(ctx, LoginMFAInput{Token: res.MFAToken, Code: "000000"}); !domain.Is(err, domain.ErrInvalidMFACode) {
			t.Fatalf("intento %d: %v", i, err)
		}
	}
	// Agotados los intentos, ni el código correcto sirve: hay que volver a iniciar sesión.
	if _, err := m.svc.LoginMFA(ctx, LoginMFAInput{Token: res.MFAToken, Code: m.code(secret)}); !domain.Is(err, domain.ErrInvalidMFAToken) {
		t.Fatalf("después de %d fallos: %v", domain.MFAMaxChallengeAttempts, err)
	}
	if got := len(m.users.byID[m.user.ID].MFA.Challenges); got != 0 {
		t.Errorf("quedan %d desafíos", got)
	}
}

func TestLoginMFAInvalidAndExpiredTokens(t *testing.T) {
	m := newMFAEnv(t)
	secret, _ := m.enroll(t)
	m.now = m.now.Add(domain.TOTPPeriod)
	ctx := context.Background()
	for _, tok := range []string{"", "sin-punto", ".x", m.user.ID + ".", m.user.ID + ".inventado", "no-existe.abc", strings.Repeat("a", 200)} {
		if _, err := m.svc.LoginMFA(ctx, LoginMFAInput{Token: tok, Code: m.code(secret)}); !domain.Is(err, domain.ErrInvalidMFAToken) {
			t.Errorf("token %q: %v", tok, err)
		}
	}
	res := m.login(t)
	m.now = m.now.Add(domain.MFAChallengeTTL + time.Second)
	if _, err := m.svc.LoginMFA(ctx, LoginMFAInput{Token: res.MFAToken, Code: m.code(secret)}); !domain.Is(err, domain.ErrInvalidMFAToken) {
		t.Errorf("mfaToken vencido: %v", err)
	}
}

func TestLoginMFAKeepsOnlyLastChallenges(t *testing.T) {
	m := newMFAEnv(t)
	m.enroll(t)
	var first string
	for i := 0; i < domain.MFAMaxChallenges+2; i++ {
		res := m.login(t)
		if i == 0 {
			first = res.MFAToken
		}
	}
	if got := len(m.users.byID[m.user.ID].MFA.Challenges); got != domain.MFAMaxChallenges {
		t.Errorf("desafíos guardados = %d, quería %d", got, domain.MFAMaxChallenges)
	}
	if _, err := m.svc.LoginMFA(context.Background(), LoginMFAInput{Token: first, Code: "123456"}); !domain.Is(err, domain.ErrInvalidMFAToken) {
		t.Errorf("el mfaToken más viejo debió descartarse: %v", err)
	}
}

func TestRecoveryCodeLoginOnce(t *testing.T) {
	m := newMFAEnv(t)
	_, codes := m.enroll(t)
	ctx := context.Background()
	res := m.login(t)
	out, err := m.svc.LoginMFA(ctx, LoginMFAInput{Token: res.MFAToken, Code: strings.ToLower(codes[0])})
	if err != nil || !strings.HasSuffix(out.Tokens.AccessToken, ":otp") {
		t.Fatalf("código de recuperación: %+v, %v", out, err)
	}
	if got := m.users.byID[m.user.ID].MFA.RecoveryRemaining; got != domain.RecoveryCodeCount-1 {
		t.Errorf("restantes = %d", got)
	}
	again := m.login(t)
	if _, err := m.svc.LoginMFA(ctx, LoginMFAInput{Token: again.MFAToken, Code: codes[0]}); !domain.Is(err, domain.ErrInvalidMFACode) {
		t.Fatalf("el código de recuperación se usó dos veces: %v", err)
	}
	if _, err := m.svc.LoginMFA(ctx, LoginMFAInput{Token: again.MFAToken, Code: codes[1]}); err != nil {
		t.Errorf("otro código de recuperación debe servir: %v", err)
	}
	if !strings.Contains(m.events.names(), "mfa.recovery_used") {
		t.Errorf("eventos = %s", m.events.names())
	}
}

func TestMFARateLimit(t *testing.T) {
	lim := &fakeLimiter{left: 3} // enrolar y confirmar usan 2; el login MFA, el tercero
	m := newMFAEnv(t, func(d *Deps) { d.Limiter = lim })
	secret, _ := m.enroll(t)
	m.now = m.now.Add(domain.TOTPPeriod)
	res := m.login(t)
	ctx := context.Background()
	if _, err := m.svc.LoginMFA(ctx, LoginMFAInput{Token: res.MFAToken, Code: "000000"}); !domain.Is(err, domain.ErrInvalidMFACode) {
		t.Fatalf("tercer intento: %v", err)
	}
	if _, err := m.svc.LoginMFA(ctx, LoginMFAInput{Token: res.MFAToken, Code: m.code(secret)}); !errors.Is(err, ErrMFATooManyAttempts) {
		t.Fatalf("pasado el límite, ni el código correcto debe pasar: %v", err)
	}
	if !strings.Contains(m.events.names(), "ratelimit.blocked") {
		t.Errorf("eventos = %s", m.events.names())
	}
}

func TestMFARateLimitFallbackAndFailOpen(t *testing.T) {
	down := &fakeLimiter{err: errors.New("redis caído")}
	local := &fakeLimiter{left: 0}
	m := newMFAEnv(t, func(d *Deps) { d.Limiter, d.LimiterFallback = down, local })
	if _, err := m.svc.EnrollMFA(context.Background(), m.user.ID, "una-contrasena-larga"); !errors.Is(err, ErrMFATooManyAttempts) {
		t.Errorf("con Redis caído debe valer el límite local: %v", err)
	}
	if local.calls == 0 {
		t.Error("no se consultó el respaldo local")
	}
	both := &fakeLimiter{err: errors.New("caído")}
	m2 := newMFAEnv(t, func(d *Deps) { d.Limiter, d.LimiterFallback = both, both })
	if _, err := m2.svc.EnrollMFA(context.Background(), m2.user.ID, "una-contrasena-larga"); err != nil {
		t.Errorf("sin ningún limitador el servicio no se corta: %v", err)
	}
}

func TestDisableMFA(t *testing.T) {
	m := newMFAEnv(t)
	secret, codes := m.enroll(t)
	ctx := context.Background()
	m.now = m.now.Add(domain.TOTPPeriod)

	if err := m.svc.DisableMFA(ctx, m.user.ID, "mala", m.code(secret)); !domain.Is(err, domain.ErrWrongPassword) {
		t.Errorf("contraseña incorrecta: %v", err)
	}
	if err := m.svc.DisableMFA(ctx, m.user.ID, "una-contrasena-larga", "000000"); !domain.Is(err, domain.ErrInvalidMFACode) {
		t.Errorf("código incorrecto: %v", err)
	}
	if !m.users.byID[m.user.ID].MFA.Enabled() {
		t.Fatal("se desactivó con credenciales incorrectas")
	}
	if err := m.svc.DisableMFA(ctx, m.user.ID, "una-contrasena-larga", codes[2]); err != nil {
		t.Fatalf("con código de recuperación: %v", err)
	}
	if got := m.users.byID[m.user.ID].MFA; got.Enabled() || got.Secret != "" || got.RecoveryRemaining != 0 || len(m.store.recovery[m.user.ID]) != 0 {
		t.Errorf("quedó material del factor: %+v", got)
	}
	if err := m.svc.DisableMFA(ctx, m.user.ID, "una-contrasena-larga", "123456"); !domain.Is(err, domain.ErrMFANotEnabled) {
		t.Errorf("desactivar sin factor: %v", err)
	}
	if res := m.login(t); res.MFARequired || res.Tokens.AccessToken == "" {
		t.Errorf("sin factor el login vuelve a ser de un paso: %+v", res)
	}
	if !strings.Contains(m.events.names(), "mfa.disabled") {
		t.Errorf("eventos = %s", m.events.names())
	}
}

func TestAdminCannotDisableMFAWhenRequired(t *testing.T) {
	for _, required := range []bool{true, false} {
		m := newMFAEnv(t, func(d *Deps) { d.AdminMFARequired = required })
		secret, _ := m.enroll(t)
		stored := m.users.byID[m.user.ID]
		stored.Role = domain.RoleAdmin
		m.users.byID[m.user.ID] = stored
		m.now = m.now.Add(domain.TOTPPeriod)
		err := m.svc.DisableMFA(context.Background(), m.user.ID, "una-contrasena-larga", m.code(secret))
		if required && !domain.Is(err, domain.ErrMFADisableForbidden) {
			t.Errorf("admin con MFA obligatoria: %v", err)
		}
		if !required && err != nil {
			t.Errorf("admin con MFA opcional: %v", err)
		}
	}
}

func TestMFAEventsCarryNoSecrets(t *testing.T) {
	m := newMFAEnv(t)
	secret, codes := m.enroll(t)
	m.now = m.now.Add(domain.TOTPPeriod)
	res := m.login(t)
	_, _ = m.svc.LoginMFA(context.Background(), LoginMFAInput{Token: res.MFAToken, Code: "000000"})
	_, _ = m.svc.LoginMFA(context.Background(), LoginMFAInput{Token: res.MFAToken, Code: codes[0]})
	for _, e := range *m.events {
		line := e.Name + e.Result + e.Severity + e.Subject
		noSecrets(t, line, "una-contrasena-larga", res.MFAToken, domain.EncodeTOTPSecret(secret), m.code(secret), codes[0], "ana@example.com")
		if e.Subject != "user:"+m.user.ID && e.Subject != "unknown" {
			t.Errorf("sujeto no seudónimo: %q", e.Subject)
		}
	}
}

func TestMFAOperationsOnGoneAccount(t *testing.T) {
	m := newMFAEnv(t)
	ctx := context.Background()
	if _, err := m.svc.EnrollMFA(ctx, "no-existe", "x"); !domain.Is(err, domain.ErrInvalidSession) {
		t.Errorf("EnrollMFA: %v", err)
	}
	if _, err := m.svc.ConfirmMFA(ctx, "no-existe", "123456"); !domain.Is(err, domain.ErrInvalidSession) {
		t.Errorf("ConfirmMFA: %v", err)
	}
	if err := m.svc.DisableMFA(ctx, "no-existe", "x", "123456"); !domain.Is(err, domain.ErrInvalidSession) {
		t.Errorf("DisableMFA: %v", err)
	}
}
