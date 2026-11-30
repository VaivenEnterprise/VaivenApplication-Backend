// Package mongo persiste la bitácora de auditoría como una cadena de solo anexar.
package mongo

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	"go.mongodb.org/mongo-driver/v2/bson"
	drv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
)

// Collection es la colección dedicada de auditoría.
const Collection = "audit_log"

const maxAppendAttempts = 5

// Repository implementa el puerto de escritura sin operaciones de modificación.
type Repository struct{ entries *drv.Collection }

var _ audit.Recorder = (*Repository)(nil)

// New crea un repositorio que lee la cabeza del primario y escribe con mayoría.
func New(db *drv.Database) *Repository {
	return &Repository{entries: db.Collection(Collection, options.Collection().
		SetReadPreference(readpref.Primary()).SetWriteConcern(writeconcern.Majority()))}
}

type document struct {
	Seq       int64         `bson:"seq"`
	Actor     string        `bson:"actor"`
	Action    audit.Action  `bson:"action"`
	Target    string        `bson:"target"`
	At        time.Time     `bson:"at"`
	RequestID string        `bson:"requestId"`
	Outcome   audit.Outcome `bson:"outcome"`
	PrevHash  string        `bson:"prevHash"`
	Hash      string        `bson:"hash"`
	CreatedAt time.Time     `bson:"createdAt"`
	UpdatedAt time.Time     `bson:"updatedAt"`
}

// Record agrega un enlace y recalcula la cabeza al perder una carrera de inserción.
func (r *Repository) Record(ctx context.Context, entry audit.Entry) error {
	if err := entry.Validate(); err != nil {
		return err
	}
	for range maxAppendAttempts {
		seq, previous, err := r.head(ctx)
		if err != nil {
			return err
		}
		link, err := audit.NewLink(seq+1, entry, previous)
		if err != nil {
			return err
		}
		_, err = r.entries.InsertOne(ctx, document{
			Seq: link.Seq, Actor: link.Actor, Action: link.Action, Target: link.Target,
			At: link.At, RequestID: link.RequestID, Outcome: link.Outcome,
			PrevHash: hex.EncodeToString(link.PrevHash[:]), Hash: hex.EncodeToString(link.Hash[:]),
			CreatedAt: link.At, UpdatedAt: link.At,
		})
		if err == nil {
			return nil
		}
		// MongoDB aborta una transacción con clave duplicada. Quien la inició
		// debe repetirla completa con un contexto de transacción nuevo.
		if !drv.IsDuplicateKeyError(err) || drv.SessionFromContext(ctx) != nil {
			return fmt.Errorf("insertar entrada de auditoría: %w", err)
		}
	}
	return errors.New("se agotaron los intentos de anexar la entrada de auditoría")
}

func (r *Repository) head(ctx context.Context) (int64, audit.Digest, error) {
	var head struct {
		Seq  int64  `bson:"seq"`
		Hash string `bson:"hash"`
	}
	err := r.entries.FindOne(ctx, bson.D{}, options.FindOne().
		SetSort(bson.D{{Key: "seq", Value: -1}}).
		SetProjection(bson.D{{Key: "seq", Value: 1}, {Key: "hash", Value: 1}, {Key: "_id", Value: 0}})).Decode(&head)
	if errors.Is(err, drv.ErrNoDocuments) {
		return 0, audit.Genesis(), nil
	}
	if err != nil {
		return 0, audit.Digest{}, fmt.Errorf("leer cabeza de auditoría: %w", err)
	}
	var digest audit.Digest
	n, err := hex.Decode(digest[:], []byte(head.Hash))
	if err != nil || n != len(digest) || head.Seq <= 0 {
		return 0, audit.Digest{}, errors.New("cabeza de auditoría inválida")
	}
	return head.Seq, digest, nil
}
