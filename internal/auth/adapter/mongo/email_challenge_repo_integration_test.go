//go:build integration

package mongo

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	adaptermongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/mongo"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
)

func TestIntegrationEmailChallengeConsumption(t *testing.T) {
	ctx := context.Background()
	repo := NewEmailChallengeRepo(newSchemaDB(t))
	require.NoError(t, repo.EnsureIndexes(ctx))
	indexes, err := repo.col.Indexes().ListSpecifications(ctx)
	require.NoError(t, err)
	var hasTTL bool
	for _, index := range indexes {
		if index.Name == "expiresAt_ttl" {
			hasTTL = true
			require.NotNil(t, index.ExpireAfterSeconds)
			require.Zero(t, *index.ExpireAfterSeconds)
		}
	}
	require.True(t, hasTTL)
	now := time.Now().UTC().Truncate(time.Millisecond)
	record := emailChallengeDoc{
		Key: "email-challenge", Nonce: "version", Purpose: domain.PurposeEmailVerification,
		UserID: "account", CodeDigest: []byte("digest"), CreatedAt: now, UpdatedAt: now,
		ExpiresAt: now.Add(domain.EmailCodeTTL),
	}
	_, err = repo.col.InsertOne(ctx, record)
	require.NoError(t, err)
	_, ok, err := repo.Find(ctx, record.Key, record.ExpiresAt)
	require.NoError(t, err)
	require.False(t, ok, "expiry must be enforced before the TTL monitor deletes")

	type result struct {
		consumed bool
		err      error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for range cap(results) {
		go func() {
			<-start
			consumed, err := repo.Consume(ctx, record.Key, record.Nonce, now)
			results <- result{consumed, err}
		}()
	}
	close(start)
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.NotEqual(t, first.consumed, second.consumed)

	record.Key = "attempts"
	_, err = repo.col.InsertOne(ctx, record)
	require.NoError(t, err)
	for range domain.EmailCodeAttempts {
		require.NoError(t, repo.CountFailure(ctx, record.Key, record.Nonce, now))
	}
	consumed, err := repo.Consume(ctx, record.Key, record.Nonce, now)
	require.NoError(t, err)
	require.False(t, consumed)
}

func TestIntegrationEmailChallengeLeaseAndReplacement(t *testing.T) {
	ctx := context.Background()
	repo := NewEmailChallengeRepo(newSchemaDB(t))
	now := time.Now().UTC().Truncate(time.Millisecond)
	ch := usecase.EmailChallenge{
		Key: "delivery", Nonce: "generation-1", Purpose: domain.PurposePasswordReset,
		Recipient: []byte("ciphertext"), CreatedAt: now, DueAt: now, ExpiresAt: now.Add(domain.EmailCodeTTL),
	}
	require.NoError(t, repo.Enqueue(ctx, ch))
	original, ok, err := repo.Claim(ctx, now, now.Add(30*time.Second))
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, ch.Nonce, original.Nonce)

	early := ch
	early.Nonce = "early-generation"
	early.CreatedAt = now.Add(10 * time.Second)
	require.NoError(t, repo.Enqueue(ctx, early))
	_, ok, err = repo.Claim(ctx, early.CreatedAt, early.CreatedAt.Add(30*time.Second))
	require.NoError(t, err)
	require.False(t, ok)

	next := ch
	next.Nonce = "generation-2"
	next.CreatedAt = now.Add(domain.EmailResendInterval)
	next.DueAt = next.CreatedAt
	require.NoError(t, repo.Enqueue(ctx, next))
	got, ok, err := repo.Claim(ctx, next.CreatedAt, next.CreatedAt.Add(30*time.Second))
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, next.Nonce, got.Nonce)
	require.NoError(t, repo.Release(ctx, original, nil))

	got.UserID, got.CodeDigest, got.EmailBinding = "account", []byte("digest"), []byte("binding")
	prepared, err := repo.Prepare(ctx, got, next.CreatedAt)
	require.NoError(t, err)
	require.True(t, prepared)
	require.NoError(t, repo.Release(ctx, got, nil))
	issued, ok, err := repo.Find(ctx, next.Key, next.CreatedAt)
	require.NoError(t, err)
	require.True(t, ok)
	require.Empty(t, issued.Recipient)
}

func TestIntegrationPasswordResetRollbackKeepsChallengeAndSessions(t *testing.T) {
	ctx := context.Background()
	db := newSchemaDB(t)
	users := NewUserRepo(db)
	refresh := NewRefreshRepo(db)
	challenges := NewEmailChallengeRepo(db)
	u, err := users.Create(ctx, newUser("rollback@example.net"))
	require.NoError(t, err)
	now := time.Now().UTC().Truncate(time.Millisecond)
	token := domain.RefreshToken{
		UserID: u.ID, FamilyID: "live-family", TokenHash: "live-hash", ExpiresAt: now.Add(time.Hour), CreatedAt: now,
	}
	require.NoError(t, refresh.Create(ctx, token))
	ch := emailChallengeDoc{
		Key: "rollback", Nonce: "current", UserID: u.ID, Purpose: domain.PurposePasswordReset,
		CodeDigest: []byte("digest"), CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(domain.EmailCodeTTL),
	}
	_, err = challenges.col.InsertOne(ctx, ch)
	require.NoError(t, err)

	abort := errors.New("abort before commit")
	err = adaptermongo.NewTxRunner(db).Do(ctx, func(ctx context.Context) error {
		ok, err := challenges.Consume(ctx, ch.Key, ch.Nonce, now)
		if err != nil || !ok {
			return errors.New("could not consume challenge in transaction")
		}
		ok, err = users.ResetPassword(ctx, u.ID, u.Email, "replacement-hash", u.CredentialGeneration, now)
		if err != nil || !ok {
			return errors.New("could not replace hash in transaction")
		}
		if err := refresh.DeleteAllForUser(ctx, u.ID); err != nil {
			return err
		}
		return abort
	})
	require.ErrorIs(t, err, abort)
	after, err := users.ByID(ctx, u.ID)
	require.NoError(t, err)
	require.Equal(t, u.PasswordHash, after.PasswordHash)
	require.Equal(t, u.CredentialGeneration, after.CredentialGeneration)
	_, err = refresh.ByHash(ctx, token.TokenHash)
	require.NoError(t, err)
	_, open, err := challenges.Find(ctx, ch.Key, now)
	require.NoError(t, err)
	require.True(t, open)
}
