package mongo

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
)

// mfaDoc es el subdocumento «mfa» de users (spec 019). Los secretos están
// cifrados (AES-GCM) y solo se guarda el hash de los códigos de recuperación y
// de los mfaToken. Todo campo vacío se omite: nunca se escribe null.
type mfaDoc struct {
	Secret     string         `bson:"secret,omitempty"`
	Pending    string         `bson:"pending,omitempty"`
	PendingAt  *time.Time     `bson:"pendingAt,omitempty"`
	EnabledAt  *time.Time     `bson:"enabledAt,omitempty"`
	LastStep   int64          `bson:"lastStep,omitempty"`
	Recovery   []string       `bson:"recovery,omitempty"`
	Challenges []challengeDoc `bson:"challenges,omitempty"`
}

type challengeDoc struct {
	Hash      string    `bson:"hash"`
	ExpiresAt time.Time `bson:"expiresAt"`
	Attempts  int64     `bson:"attempts,omitempty"`
}

func (d *mfaDoc) toDomain() domain.MFA {
	if d == nil {
		return domain.MFA{}
	}
	m := domain.MFA{
		Secret: d.Secret, Pending: d.Pending, PendingAt: utcPtr(d.PendingAt), EnabledAt: utcPtr(d.EnabledAt),
		LastStep: d.LastStep, RecoveryRemaining: len(d.Recovery),
	}
	for _, c := range d.Challenges {
		m.Challenges = append(m.Challenges, domain.MFAChallenge{Hash: c.Hash, ExpiresAt: c.ExpiresAt.UTC(), Attempts: int(c.Attempts)})
	}
	return m
}

func activeID(id string) (bson.D, bool) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, false
	}
	return bson.D{{Key: "_id", Value: oid}, {Key: "status", Value: string(domain.StatusActive)}}, true
}

func withFilter(base bson.D, extra ...bson.E) bson.D {
	return append(append(bson.D{}, base...), extra...)
}

// SetPendingMFA guarda el secreto cifrado de un enrolamiento sin confirmar,
// solo en una cuenta activa sin el factor activo.
func (r *UserRepo) SetPendingMFA(ctx context.Context, id, pendingEnc string, now time.Time) (bool, error) {
	f, ok := activeID(id)
	if !ok {
		return false, nil
	}
	res, err := r.col.UpdateOne(ctx,
		withFilter(f, bson.E{Key: "mfa.enabledAt", Value: bson.D{{Key: "$exists", Value: false}}}),
		bson.D{
			{Key: "$set", Value: bson.D{
				{Key: "mfa.pending", Value: pendingEnc}, {Key: "mfa.pendingAt", Value: now},
				{Key: "updatedAt", Value: now},
			}},
			{Key: "$inc", Value: bson.D{{Key: "version", Value: 1}}},
		})
	if err != nil {
		return false, fmt.Errorf("users: mfa pendiente: %w", err)
	}
	return res.MatchedCount == 1, nil
}

// ActivateMFA activa el factor si pendingEnc sigue siendo el secreto pendiente
// (un enrolamiento nuevo lo reemplaza y esta confirmación pierde).
func (r *UserRepo) ActivateMFA(ctx context.Context, id, pendingEnc string, step int64, recoveryHashes []string, now time.Time) (bool, error) {
	f, ok := activeID(id)
	if !ok {
		return false, nil
	}
	res, err := r.col.UpdateOne(ctx,
		withFilter(f,
			bson.E{Key: "mfa.pending", Value: pendingEnc},
			bson.E{Key: "mfa.enabledAt", Value: bson.D{{Key: "$exists", Value: false}}}),
		bson.D{
			{Key: "$set", Value: bson.D{
				{Key: "mfa.secret", Value: pendingEnc}, {Key: "mfa.enabledAt", Value: now},
				{Key: "mfa.lastStep", Value: step}, {Key: "mfa.recovery", Value: recoveryHashes},
				{Key: "updatedAt", Value: now},
			}},
			{Key: "$unset", Value: bson.D{{Key: "mfa.pending", Value: ""}, {Key: "mfa.pendingAt", Value: ""}}},
			{Key: "$inc", Value: bson.D{{Key: "version", Value: 1}}},
		})
	if err != nil {
		return false, fmt.Errorf("users: activar mfa: %w", err)
	}
	return res.ModifiedCount == 1, nil
}

// AdvanceMFAStep acepta el paso solo si es mayor que el último aceptado. La
// condición va en el filtro, así que dos envíos simultáneos del mismo código no
// pasan los dos.
func (r *UserRepo) AdvanceMFAStep(ctx context.Context, id string, step int64) (bool, error) {
	f, ok := activeID(id)
	if !ok {
		return false, nil
	}
	res, err := r.col.UpdateOne(ctx,
		withFilter(f,
			bson.E{Key: "mfa.enabledAt", Value: bson.D{{Key: "$exists", Value: true}}},
			bson.E{Key: "$or", Value: bson.A{
				bson.D{{Key: "mfa.lastStep", Value: bson.D{{Key: "$lt", Value: step}}}},
				bson.D{{Key: "mfa.lastStep", Value: bson.D{{Key: "$exists", Value: false}}}},
			}}),
		bson.D{{Key: "$set", Value: bson.D{{Key: "mfa.lastStep", Value: step}}}})
	if err != nil {
		return false, fmt.Errorf("users: avanzar paso de mfa: %w", err)
	}
	return res.ModifiedCount == 1, nil
}

// ConsumeRecoveryCode borra el hash del código; solo uno de dos usos
// simultáneos modifica el documento.
func (r *UserRepo) ConsumeRecoveryCode(ctx context.Context, id, hash string) (bool, error) {
	f, ok := activeID(id)
	if !ok {
		return false, nil
	}
	res, err := r.col.UpdateOne(ctx,
		withFilter(f, bson.E{Key: "mfa.recovery", Value: hash}),
		bson.D{{Key: "$pull", Value: bson.D{{Key: "mfa.recovery", Value: hash}}}})
	if err != nil {
		return false, fmt.Errorf("users: código de recuperación: %w", err)
	}
	return res.ModifiedCount == 1, nil
}

// DisableMFA quita todo el material del factor con $unset (nunca null).
func (r *UserRepo) DisableMFA(ctx context.Context, id string, now time.Time) (bool, error) {
	f, ok := activeID(id)
	if !ok {
		return false, nil
	}
	res, err := r.col.UpdateOne(ctx,
		withFilter(f, bson.E{Key: "mfa", Value: bson.D{{Key: "$exists", Value: true}}}),
		bson.D{
			{Key: "$unset", Value: bson.D{{Key: "mfa", Value: ""}}},
			{Key: "$set", Value: bson.D{{Key: "updatedAt", Value: now}}},
			{Key: "$inc", Value: bson.D{{Key: "version", Value: 1}}},
		})
	if err != nil {
		return false, fmt.Errorf("users: desactivar mfa: %w", err)
	}
	return res.ModifiedCount == 1, nil
}

// AddMFAChallenge agrega el mfaToken (su hash) y conserva solo los últimos max.
func (r *UserRepo) AddMFAChallenge(ctx context.Context, id string, c domain.MFAChallenge, max int) error {
	f, ok := activeID(id)
	if !ok {
		return domain.ErrUserNotFound
	}
	res, err := r.col.UpdateOne(ctx,
		withFilter(f, bson.E{Key: "mfa.enabledAt", Value: bson.D{{Key: "$exists", Value: true}}}),
		bson.D{{Key: "$push", Value: bson.D{{Key: "mfa.challenges", Value: bson.D{
			{Key: "$each", Value: bson.A{challengeDoc{Hash: c.Hash, ExpiresAt: c.ExpiresAt}}},
			{Key: "$slice", Value: -max},
		}}}}})
	if err != nil {
		return fmt.Errorf("users: guardar mfaToken: %w", err)
	}
	if res.MatchedCount == 0 {
		return domain.ErrUserNotFound
	}
	return nil
}

// ConsumeMFAChallenge borra el mfaToken; devuelve true solo a quien lo borró.
func (r *UserRepo) ConsumeMFAChallenge(ctx context.Context, id, hash string) (bool, error) {
	f, ok := activeID(id)
	if !ok {
		return false, nil
	}
	res, err := r.col.UpdateOne(ctx,
		withFilter(f, bson.E{Key: "mfa.challenges.hash", Value: hash}),
		bson.D{{Key: "$pull", Value: bson.D{{Key: "mfa.challenges", Value: bson.D{{Key: "hash", Value: hash}}}}}})
	if err != nil {
		return false, fmt.Errorf("users: consumir mfaToken: %w", err)
	}
	return res.ModifiedCount == 1, nil
}

// FailMFAChallenge cuenta un intento fallido del mfaToken.
func (r *UserRepo) FailMFAChallenge(ctx context.Context, id, hash string) error {
	f, ok := activeID(id)
	if !ok {
		return nil
	}
	_, err := r.col.UpdateOne(ctx,
		withFilter(f, bson.E{Key: "mfa.challenges.hash", Value: hash}),
		bson.D{{Key: "$inc", Value: bson.D{{Key: "mfa.challenges.$[c].attempts", Value: 1}}}},
		options.UpdateOne().SetArrayFilters([]any{bson.D{{Key: "c.hash", Value: hash}}}))
	if err != nil {
		return fmt.Errorf("users: intento fallido de mfaToken: %w", err)
	}
	return nil
}
