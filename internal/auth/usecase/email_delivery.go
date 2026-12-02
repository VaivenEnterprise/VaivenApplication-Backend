package usecase

import (
	"context"
	"crypto/hmac"
	"encoding/binary"
	"fmt"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

const (
	emailLeaseTime = 30 * time.Second
	emailBatchSize = 8
)

// ProcessEmailJobs handles one bounded pass through pending account emails.
// Only delivery counts and a generic operational error leave this service.
func (s *EmailService) ProcessEmailJobs(ctx context.Context) (int, error) {
	var sent int
	var result error
	for range emailBatchSize {
		now := s.now()
		ch, ok, err := s.d.Challenges.Claim(ctx, now, now.Add(emailLeaseTime))
		if err != nil {
			return sent, ErrEmailUnavailable.Wrap(err)
		}
		if !ok {
			break
		}
		delivered, err := s.deliver(ctx, ch)
		if err != nil {
			result = ErrEmailUnavailable.Wrap(err)
		}
		if delivered {
			sent++
		}
	}
	return sent, result
}

func (s *EmailService) deliver(ctx context.Context, ch EmailChallenge) (bool, error) {
	u, err := s.deliveryAccount(ctx, ch)
	if domain.Is(err, domain.ErrUserNotFound) {
		return false, s.d.Challenges.Release(ctx, ch, nil)
	}
	if err != nil {
		return false, s.retryDelivery(ctx, ch, err)
	}
	binding := s.emailBinding(u)
	if !u.EmailEligible(ch.Purpose) || u.CreatedAt.After(ch.CreatedAt) ||
		(len(ch.CodeDigest) > 0 && (ch.UserID != u.ID || !hmac.Equal(ch.EmailBinding, binding) ||
			ch.CredentialGeneration != u.CredentialGeneration)) {
		return false, s.d.Challenges.Release(ctx, ch, nil)
	}
	code := s.deliveryCode(ch)
	ch.UserID, ch.EmailBinding, ch.CodeDigest = u.ID, binding, s.codeDigest(ch, code)
	ch.CredentialGeneration = u.CredentialGeneration
	now := s.now()
	if !now.Before(ch.DueAt) {
		return false, nil
	}
	prepared, err := s.d.Challenges.Prepare(ctx, ch, now)
	if err != nil || !prepared {
		return false, err
	}
	// Keep SMTP inside the lease and challenge lifetime, including during shutdown.
	deadline := ch.DueAt
	if ch.ExpiresAt.Before(deadline) {
		deadline = ch.ExpiresAt
	}
	sendCtx, cancel := context.WithTimeout(ctx, deadline.Sub(s.now()))
	defer cancel()
	if err := s.d.Sender.Send(sendCtx, u.Email, ch.Purpose, code, s.verifyLink(ch)); err != nil {
		return false, s.retryDelivery(ctx, ch, err)
	}
	return true, s.d.Challenges.Release(ctx, ch, nil)
}

func (s *EmailService) deliveryAccount(ctx context.Context, ch EmailChallenge) (domain.User, error) {
	if ch.Purpose == domain.PurposeEmailVerification {
		// Rotation changes the lookup key, so a previously queued code could not be confirmed.
		if ch.Key != emailKey(s.key, ch.Purpose, ch.UserID) {
			return domain.User{}, domain.ErrUserNotFound
		}
		return s.d.Accounts.ByID(ctx, ch.UserID)
	}
	size := s.box.NonceSize()
	if len(ch.Recipient) <= size {
		return domain.User{}, domain.ErrUserNotFound
	}
	raw, err := s.box.Open(nil, ch.Recipient[:size], ch.Recipient[size:], emailAAD(ch))
	if err != nil {
		// A rotated secret or an invalid record can no longer be delivered.
		return domain.User{}, domain.ErrUserNotFound
	}
	return s.d.Accounts.ByEmail(ctx, string(raw))
}

func (s *EmailService) deliveryCode(ch EmailChallenge) string {
	const codeSpace = uint64(100_000_000)
	sample := emailMAC(s.key, "delivery-code", ch.Key, ch.Nonce)
	return fmt.Sprintf("%08d", binary.BigEndian.Uint64(sample)%codeSpace)
}

func (s *EmailService) retryDelivery(ctx context.Context, ch EmailChallenge, cause error) error {
	delay := 10 * time.Second
	if ch.DeliveryAttempts == 2 {
		delay = 30 * time.Second
	}
	next := s.now().Add(delay)
	var retryAt *time.Time
	if ch.DeliveryAttempts < EmailDeliveryAttempts && next.Before(ch.ExpiresAt) {
		retryAt = &next
	}
	if err := s.d.Challenges.Release(ctx, ch, retryAt); err != nil {
		return err
	}
	return cause
}
