package usecase

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

type emailStoreFake struct {
	challenges map[string]EmailChallenge
	failures   map[string]int
	err        error // si no es nil, Find falla
}

func (f *emailStoreFake) Enqueue(_ context.Context, ch EmailChallenge) error {
	if old, ok := f.challenges[ch.Key]; !ok || !old.CreatedAt.Add(domain.EmailResendInterval).After(ch.CreatedAt) {
		f.challenges[ch.Key] = ch
		f.failures[ch.Key] = 0
	}
	return nil
}

func (f *emailStoreFake) Find(_ context.Context, key string, now time.Time) (EmailChallenge, bool, error) {
	if f.err != nil {
		return EmailChallenge{}, false, f.err
	}
	ch := f.challenges[key]
	return ch, len(ch.CodeDigest) > 0 && ch.ExpiresAt.After(now) && f.failures[key] < domain.EmailCodeAttempts, nil
}

func (f *emailStoreFake) CountFailure(_ context.Context, key, _ string, _ time.Time) error {
	f.failures[key]++
	return nil
}

func (f *emailStoreFake) Consume(ctx context.Context, key, nonce string, now time.Time) (bool, error) {
	ch, ok, err := f.Find(ctx, key, now)
	if ok && ch.Nonce == nonce {
		delete(f.challenges, key)
		return true, nil
	}
	return false, err
}

func (f *emailStoreFake) Claim(_ context.Context, now, leaseUntil time.Time) (EmailChallenge, bool, error) {
	for key, ch := range f.challenges {
		if !ch.DueAt.IsZero() && !ch.DueAt.After(now) && ch.ExpiresAt.After(now) && ch.DeliveryAttempts < EmailDeliveryAttempts {
			ch.DueAt = leaseUntil
			ch.DeliveryAttempts++
			f.challenges[key] = ch
			return ch, true, nil
		}
	}
	return EmailChallenge{}, false, nil
}

func (f *emailStoreFake) Prepare(_ context.Context, ch EmailChallenge, _ time.Time) (bool, error) {
	f.challenges[ch.Key] = ch
	return true, nil
}

func (f *emailStoreFake) Release(_ context.Context, ch EmailChallenge, retryAt *time.Time) error {
	stored := f.challenges[ch.Key]
	if retryAt == nil {
		stored.DueAt = time.Time{}
		stored.Recipient = nil
	} else {
		stored.DueAt = *retryAt
	}
	f.challenges[ch.Key] = stored
	return nil
}

func (f *emailStoreFake) DeleteForUser(_ context.Context, userID, resetKey string) error {
	for key, ch := range f.challenges {
		if key == resetKey || ch.UserID == userID {
			delete(f.challenges, key)
		}
	}
	return nil
}

type emailAccountsFake struct {
	*fakeUsers
	lookups int
}

func (f *emailAccountsFake) ByEmail(ctx context.Context, email string) (domain.User, error) {
	f.lookups++
	return f.fakeUsers.ByEmail(ctx, email)
}

func (f *emailAccountsFake) VerifyEmail(_ context.Context, id, email string, now time.Time) (bool, error) {
	u := f.byID[id]
	if u.Email != email || !u.EmailEligible(domain.PurposeEmailVerification) {
		return false, nil
	}
	u.EmailVerifiedAt = &now
	f.byID[id] = u
	return true, nil
}

func (f *emailAccountsFake) ResetPassword(_ context.Context, id, email, hash string, generation int64, _ time.Time) (bool, error) {
	u := f.byID[id]
	if u.Email != email || !u.EmailEligible(domain.PurposePasswordReset) || u.CredentialGeneration != generation {
		return false, nil
	}
	u.PasswordHash = hash
	u.CredentialGeneration++
	f.byID[id] = u
	return true, nil
}

type sentEmail struct {
	to      string
	purpose domain.EmailPurpose
	code    string
	link    string
}

type emailSenderFake struct {
	messages []sentEmail
	err      error
}

func (f *emailSenderFake) Send(_ context.Context, to string, purpose domain.EmailPurpose, code, link string) error {
	f.messages = append(f.messages, sentEmail{to, purpose, code, link})
	return f.err
}

func testEmailService(t *testing.T, e *env) (*EmailService, *emailStoreFake, *emailAccountsFake, *emailSenderFake, *time.Time) {
	t.Helper()
	now := e.now.UTC().Truncate(time.Millisecond)
	store := &emailStoreFake{challenges: map[string]EmailChallenge{}, failures: map[string]int{}}
	accounts := &emailAccountsFake{fakeUsers: e.users}
	sender := &emailSenderFake{}
	svc, err := NewEmailService(EmailDeps{
		Challenges: store, Accounts: accounts, Refresh: e.refresh, Hasher: e.hasher,
		Tx: noTx{}, Sender: sender, Secret: "local-testing-material-for-email-purpose", Now: func() time.Time { return now },
	})
	require.NoError(t, err)
	return svc, store, accounts, sender, &now
}

func TestEmailPasswordRecoveryQueuesUniformlyAndRevokesSessions(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	svc, store, accounts, sender, _ := testEmailService(t, e)
	email := reg.User.Email
	_, err := accounts.Create(ctx, domain.User{Email: "admin@example.net", Role: domain.RoleAdmin, Status: domain.StatusActive})
	require.NoError(t, err)
	require.NoError(t, svc.RequestPasswordReset(ctx, " "+email+"  "))
	require.NoError(t, svc.RequestPasswordReset(ctx, "admin@example.net"))
	require.NoError(t, svc.RequestPasswordReset(ctx, "unknown@example.net"))
	require.Zero(t, accounts.lookups)
	require.Empty(t, sender.messages)
	for _, ch := range store.challenges {
		for _, address := range []string{email, "admin@example.net", "unknown@example.net"} {
			require.NotContains(t, string(ch.Recipient), address)
		}
		require.NotEmpty(t, ch.Recipient)
	}
	sent, err := svc.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, sent)
	require.Len(t, sender.messages, 1)
	msg := sender.messages[0]
	require.Equal(t, email, msg.to)
	require.Equal(t, domain.PurposePasswordReset, msg.purpose)
	require.True(t, domain.ValidEmailCode(msg.code))
	require.NoError(t, svc.ConfirmPasswordReset(ctx, email, msg.code, "una-contraseña-distinta"))
	require.ErrorIs(t, svc.ConfirmPasswordReset(ctx, email, msg.code, "una-contraseña-distinta"), ErrInvalidEmailCode)
	require.ErrorIs(t, svc.ConfirmPasswordReset(ctx, "unknown@example.net", msg.code, "una-contraseña-distinta"), ErrInvalidEmailCode)
	_, err = e.svc.Refresh(ctx, reg.Tokens.RefreshToken)
	require.ErrorIs(t, err, domain.ErrInvalidSession)
	_, err = e.svc.Login(ctx, LoginInput{Email: email, Password: validRegister().Password})
	require.ErrorIs(t, err, domain.ErrInvalidCredentials)
	login, err := e.svc.Login(ctx, LoginInput{Email: email, Password: "una-contraseña-distinta"})
	require.NoError(t, err)
	require.EqualValues(t, 1, login.User.CredentialGeneration)
}

func TestEmailVerificationUsesSameCodeOnRetryAndHonorsAttempts(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	svc, _, _, sender, now := testEmailService(t, e)
	id := reg.User.ID
	require.NoError(t, svc.RequestVerification(ctx, id))
	sender.err = errBoom
	sent, err := svc.ProcessEmailJobs(ctx)
	require.True(t, domain.Is(err, ErrEmailUnavailable))
	require.Zero(t, sent)
	sender.err = nil
	*now = now.Add(10 * time.Second)
	sent, err = svc.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, sent)
	first, retry := sender.messages[0], sender.messages[1]
	require.Equal(t, first, retry)

	wrong := "00000000"
	if first.code == wrong {
		wrong = "11111111"
	}
	for range domain.EmailCodeAttempts {
		require.ErrorIs(t, svc.ConfirmVerification(ctx, id, wrong), ErrInvalidEmailCode)
	}
	require.ErrorIs(t, svc.ConfirmVerification(ctx, id, first.code), ErrInvalidEmailCode)
	*now = now.Add(domain.EmailResendInterval)
	require.NoError(t, svc.RequestVerification(ctx, id))
	_, err = svc.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	require.NoError(t, svc.ConfirmVerification(ctx, id, sender.messages[2].code))
	u, err := e.users.ByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, now, u.EmailVerifiedAt)
}

func TestEmailErasureRemovesUnresolvedRecovery(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	svc, store, _, sender, _ := testEmailService(t, e)
	require.NoError(t, svc.RequestPasswordReset(ctx, reg.User.Email))
	require.NoError(t, svc.RequestVerification(ctx, reg.User.ID))
	tx := &fakeTx{users: e.users, refresh: e.refresh}
	e.svc.d.Tx = tx
	eraser := NewEmailErasure(store, string(svc.key))
	e.svc.d.EmailErasure = func(ctx context.Context, userID, email string) error {
		require.True(t, tx.inside)
		return eraser(ctx, userID, email)
	}
	require.NoError(t, e.svc.Deactivate(ctx, reg.User.ID, validRegister().Password))
	require.Empty(t, store.challenges)
	_, err := svc.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	require.Empty(t, sender.messages)
}

func TestEmailDeliveryBoundsRetries(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	svc, store, _, sender, now := testEmailService(t, e)
	require.NoError(t, svc.RequestPasswordReset(ctx, reg.User.Email))
	sender.err = errBoom
	for _, delay := range []time.Duration{10 * time.Second, 30 * time.Second, time.Minute} {
		sent, err := svc.ProcessEmailJobs(ctx)
		require.True(t, domain.Is(err, ErrEmailUnavailable))
		require.Zero(t, sent)
		*now = now.Add(delay)
	}
	sent, err := svc.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	require.Zero(t, sent)
	require.Len(t, sender.messages, EmailDeliveryAttempts)
	for _, msg := range sender.messages {
		require.Equal(t, sender.messages[0], msg)
	}
	for _, ch := range store.challenges {
		require.Empty(t, ch.Recipient)
	}
}

func TestEmailDeliveryDiscardsQueuedCodesAfterKeyRotation(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	svc, store, accounts, sender, _ := testEmailService(t, e)
	require.NoError(t, svc.RequestVerification(ctx, reg.User.ID))
	require.NoError(t, svc.RequestPasswordReset(ctx, reg.User.Email))

	deps := svc.d
	deps.Secret = "rotated-testing-material-for-account-email"
	rotated, err := NewEmailService(deps)
	require.NoError(t, err)
	sent, err := rotated.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	require.Zero(t, sent)
	require.Empty(t, sender.messages)
	require.Zero(t, accounts.lookups)
	require.Len(t, store.challenges, 2)
	for _, ch := range store.challenges {
		require.True(t, ch.DueAt.IsZero())
		require.Empty(t, ch.Recipient)
		require.Empty(t, ch.CodeDigest)
	}

	require.NoError(t, rotated.RequestVerification(ctx, reg.User.ID))
	require.NoError(t, rotated.RequestPasswordReset(ctx, reg.User.Email))
	sent, err = rotated.ProcessEmailJobs(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, sent)
	require.Len(t, sender.messages, 2)
}

func TestRefreshCannotRotateOlderCredentialGeneration(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	reg := e.mustRegister(t)
	u := e.users.byID[reg.User.ID]
	u.CredentialGeneration++
	e.users.byID[u.ID] = u
	_, err := e.svc.Refresh(ctx, reg.Tokens.RefreshToken)
	require.ErrorIs(t, err, domain.ErrInvalidSession)
}
