package mongo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	drv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
)

// Enqueue stores a new issuance when the cooldown permits a replacement. An
// upsert racing another issuance hits the unique _id and has the same result.
func (r *EmailChallengeRepo) Enqueue(ctx context.Context, ch usecase.EmailChallenge) error {
	d := emailChallengeDoc{
		Key: ch.Key, Nonce: ch.Nonce, Purpose: ch.Purpose, Recipient: ch.Recipient, UserID: ch.UserID,
		CreatedAt: ch.CreatedAt, UpdatedAt: ch.CreatedAt, ExpiresAt: ch.ExpiresAt, DueAt: ch.DueAt,
	}
	_, err := r.col.ReplaceOne(ctx, bson.M{
		"_id": ch.Key, "createdAt": bson.M{"$lte": ch.CreatedAt.Add(-domain.EmailResendInterval)},
	}, d, options.Replace().SetUpsert(true))
	if err != nil && !drv.IsDuplicateKeyError(err) {
		return fmt.Errorf("auth email: encolar: %w", err)
	}
	return nil
}

// Claim reserves the next due job. Updating dueAt makes another claim
// impossible until the lease expires.
func (r *EmailChallengeRepo) Claim(ctx context.Context, now, leaseUntil time.Time) (usecase.EmailChallenge, bool, error) {
	var d emailChallengeDoc
	err := r.col.FindOneAndUpdate(ctx, bson.M{
		"dueAt": bson.M{"$exists": true, "$lte": now}, "expiresAt": bson.M{"$gt": now},
		"deliveryAttempts": bson.M{"$lt": usecase.EmailDeliveryAttempts},
	}, bson.M{
		"$set": bson.M{"dueAt": leaseUntil, "updatedAt": now},
		"$inc": bson.M{"deliveryAttempts": 1},
	}, options.FindOneAndUpdate().SetSort(bson.D{{Key: "dueAt", Value: 1}}).SetReturnDocument(options.After)).Decode(&d)
	if errors.Is(err, drv.ErrNoDocuments) {
		return usecase.EmailChallenge{}, false, nil
	}
	if err != nil {
		return usecase.EmailChallenge{}, false, fmt.Errorf("auth email: reservar envío: %w", err)
	}
	return d.toChallenge(), true, nil
}

func emailLease(ch usecase.EmailChallenge) bson.M {
	return bson.M{"_id": ch.Key, "nonce": ch.Nonce, "dueAt": ch.DueAt}
}

// Prepare activates the digest and account binding before the leased send.
func (r *EmailChallengeRepo) Prepare(ctx context.Context, ch usecase.EmailChallenge, now time.Time) (bool, error) {
	filter := emailLease(ch)
	filter["expiresAt"] = bson.M{"$gt": now}
	res, err := r.col.UpdateOne(ctx, filter, bson.M{"$set": bson.M{
		"userId": ch.UserID, "codeDigest": ch.CodeDigest, "emailBinding": ch.EmailBinding,
		"credentialGeneration": ch.CredentialGeneration, "updatedAt": now,
	}})
	if err != nil {
		return false, fmt.Errorf("auth email: preparar envío: %w", err)
	}
	return res.MatchedCount == 1, nil
}

// Release either schedules a retry or clears the work and the encrypted address.
// The nonce and due timestamp prevent an expired lease from modifying newer work.
func (r *EmailChallengeRepo) Release(ctx context.Context, ch usecase.EmailChallenge, retryAt *time.Time) error {
	update := bson.M{"$unset": bson.M{"dueAt": "", "recipient": ""}}
	if retryAt != nil {
		update = bson.M{"$set": bson.M{"dueAt": *retryAt}}
	}
	_, err := r.col.UpdateOne(ctx, emailLease(ch), update)
	if err != nil {
		return fmt.Errorf("auth email: liberar envío: %w", err)
	}
	return nil
}

var _ usecase.EmailChallenges = (*EmailChallengeRepo)(nil)
