package mongo

import (
	"context"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	"go.mongodb.org/mongo-driver/v2/bson"
	drv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

// Reader recorre la cadena para `admin audit-verify`. Solo lee (rol read o el
// rol de solo insertar y leer). Cumple audit.Reader.
type Reader struct{ entries *drv.Collection }

var _ audit.Reader = (*Reader)(nil)

// NewReader crea el lector; lee del primario para ver siempre la cabeza.
func NewReader(db *drv.Database) *Reader {
	return &Reader{entries: db.Collection(Collection, options.Collection().SetReadPreference(readpref.Primary()))}
}

type readDocument struct {
	ID        bson.ObjectID `bson:"_id"`
	Seq       int64         `bson:"seq"`
	Actor     string        `bson:"actor"`
	Action    audit.Action  `bson:"action"`
	Target    string        `bson:"target"`
	At        time.Time     `bson:"at"`
	RequestID string        `bson:"requestId"`
	Outcome   audit.Outcome `bson:"outcome"`
	PrevHash  string        `bson:"prevHash"`
	Hash      string        `bson:"hash"`
}

// Scan recorre audit_log por orden ascendente de seq. Un documento que no se
// puede leer con la forma esperada llega marcado Malformed, con su _id y su seq
// si se pueden leer.
func (r *Reader) Scan(ctx context.Context, fn func(audit.Record) (bool, error)) error {
	cur, err := r.entries.Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "seq", Value: 1}}))
	if err != nil {
		return fmt.Errorf("leer la cadena de auditoría: %w", err)
	}
	defer func() { _ = cur.Close(ctx) }()
	for cur.Next(ctx) {
		rec := decode(cur.Current)
		stop, err := fn(rec)
		if err != nil {
			return err
		}
		if stop {
			return nil
		}
	}
	if err := cur.Err(); err != nil {
		return fmt.Errorf("leer la cadena de auditoría: %w", err)
	}
	return nil
}

func decode(raw bson.Raw) audit.Record {
	bad := audit.Record{Malformed: true}
	if oid, ok := raw.Lookup("_id").ObjectIDOK(); ok {
		bad.ID = oid.Hex()
	}
	if n, ok := raw.Lookup("seq").Int64OK(); ok {
		bad.Seq = n
	}
	var d readDocument
	if err := bson.Unmarshal(raw, &d); err != nil {
		return bad
	}
	prev, ok1 := digest(d.PrevHash)
	hash, ok2 := digest(d.Hash)
	if !ok1 || !ok2 {
		return bad
	}
	return audit.Record{
		ID: d.ID.Hex(),
		Link: audit.Link{
			Entry: audit.Entry{Actor: d.Actor, Action: d.Action, Target: d.Target, At: d.At.UTC(), RequestID: d.RequestID, Outcome: d.Outcome},
			Seq:   d.Seq, PrevHash: prev, Hash: hash,
		},
	}
}

func digest(s string) (audit.Digest, bool) {
	var d audit.Digest
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != len(d) {
		return d, false
	}
	copy(d[:], b)
	return d, true
}
