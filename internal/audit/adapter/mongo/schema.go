package mongo

import (
	"context"
	"errors"
	"fmt"

	adaptermongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/mongo"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	"go.mongodb.org/mongo-driver/v2/bson"
	drv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Provision crea el validador y los índices con la cuenta de aprovisionamiento.
// Debe concluir antes de entregar la colección a escritores de solo anexar.
func Provision(ctx context.Context, db *drv.Database) error {
	outcome, err := adaptermongo.EnsureValidator(ctx, db, Collection, schema(), "strict", adaptermongo.ValidationActionError)
	if err != nil {
		return err
	}
	if outcome == adaptermongo.ValidatorSkipped {
		return errors.New("no se pudo instalar el validador de audit_log")
	}
	_, err = db.Collection(Collection).Indexes().CreateMany(ctx, []drv.IndexModel{
		{Keys: bson.D{{Key: "seq", Value: 1}}, Options: options.Index().SetUnique(true).SetName("audit_seq_unique")},
		{Keys: bson.D{{Key: "prevHash", Value: 1}}, Options: options.Index().SetUnique(true).SetName("audit_prev_hash_unique")},
	})
	if err != nil {
		return fmt.Errorf("crear índices de audit_log: %w", err)
	}
	return nil
}

func schema() bson.M {
	return bson.M{
		"bsonType": "object", "additionalProperties": false,
		"required": bson.A{"seq", "actor", "action", "target", "at", "requestId", "outcome", "prevHash", "hash", "createdAt", "updatedAt"},
		"properties": bson.M{
			"_id":       bson.M{"bsonType": "objectId"},
			"seq":       bson.M{"bsonType": "long", "minimum": 1},
			"actor":     bson.M{"bsonType": "string", "pattern": "^[0-9a-fA-F]{24}$"},
			"target":    bson.M{"bsonType": "string", "pattern": "^[0-9a-fA-F]{24}$"},
			"requestId": bson.M{"bsonType": "string", "pattern": "^[a-zA-Z0-9-]{1,64}$"},
			"at":        bson.M{"bsonType": "date"},
			"createdAt": bson.M{"bsonType": "date"},
			"updatedAt": bson.M{"bsonType": "date"},
			"prevHash":  bson.M{"bsonType": "string", "pattern": "^[0-9a-f]{64}$"},
			"hash":      bson.M{"bsonType": "string", "pattern": "^[0-9a-f]{64}$"},
			"outcome":   bson.M{"enum": bson.A{audit.Success, audit.Denied, audit.Failure}},
			"action": bson.M{"enum": bson.A{
				audit.AdminAddIncidentNote, audit.AdminResolveReport, audit.AdminAccessData,
				audit.SanctionApply, audit.SanctionLift, audit.IncidentClose,
				audit.PaymentReport, audit.PaymentConfirm, audit.AccountChangeEmail,
				audit.AccountChangePassword, audit.AccountChangeMFA, audit.AccountDelete,
				audit.AdminLogin, audit.RefreshReuse,
			}},
		},
	}
}
