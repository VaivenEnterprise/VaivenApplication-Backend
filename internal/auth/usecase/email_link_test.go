package usecase

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

const testLinkBase = "https://api.example.com:8443"

// linkEmailService es testEmailService con la URL del enlace (spec 026).
func linkEmailService(t *testing.T, e *env) (*EmailService, *emailStoreFake, *emailAccountsFake, *emailSenderFake, *time.Time) {
	t.Helper()
	now := e.now.UTC().Truncate(time.Millisecond)
	store := &emailStoreFake{challenges: map[string]EmailChallenge{}, failures: map[string]int{}}
	accounts := &emailAccountsFake{fakeUsers: e.users}
	sender := &emailSenderFake{}
	svc, err := NewEmailService(EmailDeps{
		Challenges: store, Accounts: accounts, Refresh: e.refresh, Hasher: e.hasher, Tx: noTx{}, Sender: sender,
		Secret: "local-testing-material-for-email-purpose", Now: func() time.Time { return now }, LinkBaseURL: testLinkBase,
	})
	require.NoError(t, err)
	return svc, store, accounts, sender, &now
}

// tokenOf saca el token del enlace del último correo.
func tokenOf(t *testing.T, sender *emailSenderFake) string {
	t.Helper()
	require.NotEmpty(t, sender.messages)
	link := sender.messages[len(sender.messages)-1].link
	require.True(t, strings.HasPrefix(link, testLinkBase+"/api/v1/auth/email-verification/link?t="), link)
	u, err := url.Parse(link)
	require.NoError(t, err)
	return u.Query().Get("t")
}

func TestVerificationEmailCarriesSignedLink(t *testing.T) { // RF-05, RF-06, CA-03
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	svc, _, accounts, sender, _ := linkEmailService(t, e)

	require.NoError(t, svc.RequestVerification(ctx, reg.User.ID))
	_, err := svc.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	require.Len(t, sender.messages, 1)
	require.Equal(t, domain.PurposeEmailVerification, sender.messages[0].purpose)
	token := tokenOf(t, sender)
	require.LessOrEqual(t, len(token), maxLinkToken)
	require.NotContains(t, sender.messages[0].link, reg.User.Email)
	require.NotContains(t, sender.messages[0].link, reg.User.ID)

	require.NoError(t, svc.VerifyLink(ctx, token))
	u, err := accounts.ByID(ctx, reg.User.ID)
	require.NoError(t, err)
	require.True(t, u.EmailVerified())

	// Ya usado: no sirve otra vez (CA-04).
	require.ErrorIs(t, svc.VerifyLink(ctx, token), ErrInvalidEmailCode)
}

func TestVerifyLinkRejectsBadTokens(t *testing.T) { // CA-04
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	svc, _, accounts, sender, now := linkEmailService(t, e)
	require.NoError(t, svc.RequestVerification(ctx, reg.User.ID))
	_, err := svc.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	token := tokenOf(t, sender)
	parts := strings.Split(token, ".")

	flip := func(s string) string {
		b := []byte(s)
		if b[0] == 'a' {
			b[0] = 'b'
		} else {
			b[0] = 'a'
		}
		return string(b)
	}
	bad := []string{
		"", "x", "a.b", "a.b.c.d", strings.Repeat("a", maxLinkToken+1),
		parts[0] + "." + parts[1] + "." + flip(parts[2]),
		parts[0] + "." + flip(parts[1]) + "." + parts[2],
		flip(parts[0]) + "." + parts[1] + "." + parts[2],
		parts[0] + "." + parts[1] + ".zz",
	}
	for _, tok := range bad {
		require.ErrorIs(t, svc.VerifyLink(ctx, tok), ErrInvalidEmailCode, tok)
	}

	// Otro servicio con otra llave no acepta el token (no se puede fabricar).
	other, err := NewEmailService(EmailDeps{
		Challenges: &emailStoreFake{challenges: map[string]EmailChallenge{}, failures: map[string]int{}},
		Accounts:   accounts, Refresh: e.refresh, Hasher: e.hasher, Tx: noTx{}, Sender: &emailSenderFake{},
		Secret: "otra-llave-de-prueba-con-mas-de-32-bytes",
	})
	require.NoError(t, err)
	require.ErrorIs(t, other.VerifyLink(ctx, token), ErrInvalidEmailCode)

	// Vencido (15 min).
	*now = now.Add(domain.EmailCodeTTL + time.Second)
	require.ErrorIs(t, svc.VerifyLink(ctx, token), ErrInvalidEmailCode)
	u, _ := accounts.ByID(ctx, reg.User.ID)
	require.False(t, u.EmailVerified())
}

func TestVerifyLinkOfOlderEmailIsInvalid(t *testing.T) { // RF-06: cada correo invalida el anterior
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	svc, _, _, sender, now := linkEmailService(t, e)
	require.NoError(t, svc.RequestVerification(ctx, reg.User.ID))
	_, err := svc.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	first := tokenOf(t, sender)

	*now = now.Add(domain.EmailResendInterval + time.Second)
	require.NoError(t, svc.RequestVerification(ctx, reg.User.ID))
	_, err = svc.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	second := tokenOf(t, sender)
	require.NotEqual(t, first, second)

	require.ErrorIs(t, svc.VerifyLink(ctx, first), ErrInvalidEmailCode)
	require.NoError(t, svc.VerifyLink(ctx, second))
}

func TestVerifyLinkStoreErrorIsUnavailable(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	svc, store, _, sender, _ := linkEmailService(t, e)
	require.NoError(t, svc.RequestVerification(ctx, reg.User.ID))
	_, err := svc.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	token := tokenOf(t, sender)
	store.err = errors.New("mongo caído")
	require.True(t, domain.Is(svc.VerifyLink(ctx, token), ErrEmailUnavailable))
}

func TestResendVerificationIsUniform(t *testing.T) { // RF-08, RNF-01, CA-06
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	svc, store, accounts, sender, now := linkEmailService(t, e)

	for _, email := range []string{"nadie@example.com", " " + strings.ToUpper(reg.User.Email) + " "} {
		require.NoError(t, svc.ResendVerification(ctx, email))
	}
	_, err := svc.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	require.Len(t, sender.messages, 1)
	require.Equal(t, reg.User.Email, sender.messages[0].to)
	require.NoError(t, svc.VerifyLink(ctx, tokenOf(t, sender)))

	// Ya verificada: no se manda nada.
	*now = now.Add(time.Hour)
	require.NoError(t, svc.ResendVerification(ctx, reg.User.Email))
	_, err = svc.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	require.Len(t, sender.messages, 1)

	require.Error(t, svc.ResendVerification(ctx, "no-es-correo"))
	accounts.failAll = errors.New("mongo caído")
	require.True(t, domain.Is(svc.ResendVerification(ctx, "x@example.com"), ErrEmailUnavailable))
	_ = store
}

func TestPasswordResetAlsoVerifiesEmail(t *testing.T) { // RF-11, CA-09
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	svc, _, accounts, sender, _ := linkEmailService(t, e)
	require.NoError(t, svc.RequestPasswordReset(ctx, reg.User.Email))
	_, err := svc.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	require.Len(t, sender.messages, 1)
	require.Empty(t, sender.messages[0].link, "la recuperación no lleva enlace")
	require.NoError(t, svc.ConfirmPasswordReset(ctx, reg.User.Email, sender.messages[0].code, "otra-contraseña-larga"))
	u, err := accounts.ByID(ctx, reg.User.ID)
	require.NoError(t, err)
	require.True(t, u.EmailVerified())
}

func TestVerificationWithoutLinkBase(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	svc, _, _, sender, _ := testEmailService(t, e)
	require.NoError(t, svc.RequestVerification(ctx, reg.User.ID))
	_, err := svc.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	require.Len(t, sender.messages, 1)
	require.Empty(t, sender.messages[0].link)
}
