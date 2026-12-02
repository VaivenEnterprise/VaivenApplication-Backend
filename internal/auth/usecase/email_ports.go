package usecase

import (
	"context"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

// EmailDeliveryAttempts bounds SMTP retries for an issuance.
const EmailDeliveryAttempts = 3

// EmailChallenge describes a durable issuance and its delivery work.
type EmailChallenge struct {
	Key                  string
	Nonce                string
	Purpose              domain.EmailPurpose
	Recipient            []byte // authenticated ciphertext for recovery, absent for verification
	UserID               string
	CodeDigest           []byte
	EmailBinding         []byte
	CredentialGeneration int64
	CreatedAt            time.Time
	ExpiresAt            time.Time
	DueAt                time.Time
	DeliveryAttempts     int
}

// EmailChallenges stores issuance, single-use confirmation and work with a lease.
type EmailChallenges interface {
	Enqueue(ctx context.Context, challenge EmailChallenge) error
	Find(ctx context.Context, key string, now time.Time) (EmailChallenge, bool, error)
	CountFailure(ctx context.Context, key, nonce string, now time.Time) error
	Consume(ctx context.Context, key, nonce string, now time.Time) (bool, error)
	Claim(ctx context.Context, now, leaseUntil time.Time) (EmailChallenge, bool, error)
	Prepare(ctx context.Context, challenge EmailChallenge, now time.Time) (bool, error)
	Release(ctx context.Context, challenge EmailChallenge, retryAt *time.Time) error
	DeleteForUser(ctx context.Context, userID, resetKey string) error
}

// EmailAccounts exposes account changes used inside a confirmation transaction.
type EmailAccounts interface {
	ByID(ctx context.Context, id string) (domain.User, error)
	ByEmail(ctx context.Context, email string) (domain.User, error)
	VerifyEmail(ctx context.Context, id, email string, now time.Time) (bool, error)
	ResetPassword(ctx context.Context, id, email, hash string, generation int64, now time.Time) (bool, error)
}

// EmailSender delivers one Spanish account message through the configured provider.
type EmailSender interface {
	// link, si no está vacío, es el botón «Verificar mi correo» (spec 026).
	Send(ctx context.Context, to string, purpose domain.EmailPurpose, code, link string) error
}
