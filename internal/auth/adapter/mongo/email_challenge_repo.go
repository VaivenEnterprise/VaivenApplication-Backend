package mongo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	drv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	adaptermongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/mongo"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
)

// EmailChallengesCollection stores the short-lived challenges and delivery work.
const EmailChallengesCollection = "auth_email_challenges"

type emailChallengeDoc struct {
	Key                  string              `bson:"_id"`
	Nonce                string              `bson:"nonce"`
	Purpose              domain.EmailPurpose `bson:"purpose"`
	Recipient            []byte              `bson:"recipient,omitempty"`
	UserID               string              `bson:"userId,omitempty"`
	CodeDigest           []byte              `bson:"codeDigest,omitempty"`
	EmailBinding         []byte              `bson:"emailBinding,omitempty"`
	CredentialGeneration int64               `bson:"credentialGeneration,omitempty"`
	CreatedAt            time.Time           `bson:"createdAt"`
	UpdatedAt            time.Time           `bson:"updatedAt"`
	ExpiresAt            time.Time           `bson:"expiresAt"`
	DueAt                time.Time           `bson:"dueAt,omitempty"`
	Failures             int                 `bson:"failures"`
	DeliveryAttempts     int                 `bson:"deliveryAttempts"`
}

func (d emailChallengeDoc) toChallenge() usecase.EmailChallenge {
	return usecase.EmailChallenge{
		Key: d.Key, Nonce: d.Nonce, Purpose: d.Purpose, Recipient: d.Recipient, UserID: d.UserID,
		CodeDigest: d.CodeDigest, EmailBinding: d.EmailBinding, CredentialGeneration: d.CredentialGeneration,
		CreatedAt: d.CreatedAt.UTC(), ExpiresAt: d.ExpiresAt.UTC(), DueAt: d.DueAt.UTC(), DeliveryAttempts: d.DeliveryAttempts,
	}
}

// EmailChallengeRepo implements the durable store for account email.
type EmailChallengeRepo struct{ col *drv.Collection }

// NewEmailChallengeRepo creates the repository on db.
func NewEmailChallengeRepo(db *drv.Database) *EmailChallengeRepo {
	return &EmailChallengeRepo{col: db.Collection(EmailChallengesCollection)}
}

// EmailChallengeIndexes declares the expiry, worker scheduling and account erasure indexes.
func EmailChallengeIndexes() []adaptermongo.IndexSpec {
	return adaptermongo.SpecsFor(EmailChallengesCollection, []drv.IndexModel{
		{Keys: bson.D{{Key: "expiresAt", Value: 1}}, Options: options.Index().SetName("expiresAt_ttl").SetExpireAfterSeconds(0)},
		{Keys: bson.D{{Key: "dueAt", Value: 1}}, Options: options.Index().SetName("dueAt_partial").SetPartialFilterExpression(
			bson.M{"dueAt": bson.M{"$exists": true}},
		)},
		{Keys: bson.D{{Key: "userId", Value: 1}}, Options: options.Index().SetName("userId")},
	}...)
}

// Indexes implements adaptermongo.IndexDeclarer.
func (r *EmailChallengeRepo) Indexes() []adaptermongo.IndexSpec { return EmailChallengeIndexes() }

// EnsureIndexes installs the challenge indexes.
func (r *EmailChallengeRepo) EnsureIndexes(ctx context.Context) error {
	_, err := r.col.Indexes().CreateMany(ctx, adaptermongo.Models(r.Indexes()))
	if err != nil {
		return fmt.Errorf("auth email: crear índices: %w", err)
	}
	return nil
}

func openEmailChallenge(key string, now time.Time) bson.M {
	return bson.M{
		"_id": key, "expiresAt": bson.M{"$gt": now}, "failures": bson.M{"$lt": domain.EmailCodeAttempts},
		"codeDigest": bson.M{"$exists": true}, "consumedAt": bson.M{"$exists": false},
	}
}

// Find returns an unconsumed and unexpired challenge with attempts remaining.
func (r *EmailChallengeRepo) Find(ctx context.Context, key string, now time.Time) (usecase.EmailChallenge, bool, error) {
	var d emailChallengeDoc
	err := r.col.FindOne(ctx, openEmailChallenge(key, now)).Decode(&d)
	if errors.Is(err, drv.ErrNoDocuments) {
		return usecase.EmailChallenge{}, false, nil
	}
	if err != nil {
		return usecase.EmailChallenge{}, false, fmt.Errorf("auth email: buscar desafío: %w", err)
	}
	return d.toChallenge(), true, nil
}

// CountFailure records a guess only against the issuance the caller read.
func (r *EmailChallengeRepo) CountFailure(ctx context.Context, key, nonce string, now time.Time) error {
	filter := openEmailChallenge(key, now)
	filter["nonce"] = nonce
	_, err := r.col.UpdateOne(ctx, filter, bson.M{"$inc": bson.M{"failures": 1}, "$set": bson.M{"updatedAt": now}})
	if err != nil {
		return fmt.Errorf("auth email: contabilizar intento: %w", err)
	}
	return nil
}

// Consume conditionally spends the current issuance inside the account transaction.
func (r *EmailChallengeRepo) Consume(ctx context.Context, key, nonce string, now time.Time) (bool, error) {
	filter := openEmailChallenge(key, now)
	filter["nonce"] = nonce
	res, err := r.col.UpdateOne(ctx, filter, bson.M{
		"$set":   bson.M{"consumedAt": now, "updatedAt": now},
		"$unset": bson.M{"dueAt": "", "codeDigest": "", "recipient": "", "emailBinding": ""},
	})
	if err != nil {
		return false, fmt.Errorf("auth email: consumir desafío: %w", err)
	}
	return res.ModifiedCount == 1, nil
}

// DeleteForUser removes all resolved work and any still-unresolved recovery for that email.
func (r *EmailChallengeRepo) DeleteForUser(ctx context.Context, userID, resetKey string) error {
	filter := bson.M{"userId": userID}
	if resetKey != "" {
		filter = bson.M{"$or": bson.A{filter, bson.M{"_id": resetKey}}}
	}
	if _, err := r.col.DeleteMany(ctx, filter); err != nil {
		return fmt.Errorf("auth email: borrar desafíos: %w", err)
	}
	return nil
}
