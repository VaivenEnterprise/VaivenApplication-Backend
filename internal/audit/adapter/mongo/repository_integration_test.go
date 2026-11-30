//go:build integration

package mongo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	tcmongo "github.com/testcontainers/testcontainers-go/modules/mongodb"
	"go.mongodb.org/mongo-driver/v2/bson"
	drv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestIntegrationAppendOnlyChain(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	const dbName, user, role = "audit_integration", "audit_writer", "audit_append"
	rootPassword, writerPassword := rand.Text(), rand.Text()
	container, err := tcmongo.Run(ctx, "mongo:7", tcmongo.WithReplicaSet("rs0"),
		tcmongo.WithUsername("root"), tcmongo.WithPassword(rootPassword))
	if container != nil {
		t.Cleanup(func() { _ = container.Terminate(context.Background()) })
	}
	if err != nil {
		t.Fatal(err)
	}
	uri, err := container.ConnectionString(ctx)
	if err != nil {
		t.Fatal(err)
	}
	admin := connectTest(t, options.Client().ApplyURI(uri).SetDirect(true))
	db := admin.Database(dbName)
	for range 2 {
		if err := Provision(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	for _, command := range []bson.D{
		{{Key: "createRole", Value: role}, {Key: "privileges", Value: bson.A{bson.D{
			{Key: "resource", Value: bson.D{{Key: "db", Value: dbName}, {Key: "collection", Value: Collection}}},
			{Key: "actions", Value: bson.A{"find", "insert"}},
		}}}, {Key: "roles", Value: bson.A{}}},
		{{Key: "createUser", Value: user}, {Key: "pwd", Value: writerPassword}, {Key: "roles", Value: bson.A{role}}},
	} {
		if err := db.RunCommand(ctx, command).Err(); err != nil {
			t.Fatalf("preparar cuenta de pruebas: %v", err)
		}
	}

	address, err := url.Parse(uri)
	if err != nil {
		t.Fatal("URI del contenedor inválida")
	}
	address.User = nil
	newWriter := func() *drv.Database {
		return connectTest(t, options.Client().ApplyURI(address.String()).SetDirect(true).
			SetAuth(options.Credential{Username: user, Password: writerPassword, AuthSource: dbName})).Database(dbName)
	}
	first, second := newWriter(), newWriter()
	const perWriter = 4
	start := make(chan struct{})
	result := make(chan error, 2)
	var ready sync.WaitGroup
	ready.Add(2)
	for i, writer := range []*Repository{New(first), New(second)} {
		go func() {
			ready.Done()
			<-start
			for j := range perWriter {
				entry := audit.Entry{
					Actor: "000000000000000000000001", Action: audit.PaymentConfirm,
					Target: "000000000000000000000002", At: time.Now(),
					RequestID: fmt.Sprintf("writer-%d-%d", i, j), Outcome: audit.Success,
				}
				if err := writer.Record(ctx, entry); err != nil {
					result <- err
					return
				}
			}
			result <- nil
		}()
	}
	ready.Wait()
	close(start)
	for range 2 {
		if err := <-result; err != nil {
			t.Error(err)
		}
	}
	if t.Failed() {
		return
	}
	entries := first.Collection(Collection)
	verifyTestChain(t, ctx, entries, 2*perWriter)

	_, err = entries.UpdateOne(ctx, bson.M{"seq": 1}, bson.M{"$set": bson.M{"requestId": "modified"}})
	requireCode(t, err, 13)
	_, err = entries.DeleteOne(ctx, bson.M{"seq": 1})
	requireCode(t, err, 13)
	_, err = entries.InsertOne(ctx, bson.M{"seq": int64(99), "extra": "synthetic"})
	requireCode(t, err, 121)
}

func connectTest(t *testing.T, opts *options.ClientOptions) *drv.Client {
	t.Helper()
	client, err := drv.Connect(opts.SetServerSelectionTimeout(15 * time.Second))
	if err != nil {
		t.Fatal("conectar cliente MongoDB de prueba")
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	return client
}

func verifyTestChain(t *testing.T, ctx context.Context, entries *drv.Collection, total int) {
	t.Helper()
	cur, err := entries.Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "seq", Value: 1}}))
	if err != nil {
		t.Fatal(err)
	}
	var stored []document
	if err := cur.All(ctx, &stored); err != nil {
		t.Fatal(err)
	}
	if len(stored) != total {
		t.Fatalf("registros = %d, se esperaban %d", len(stored), total)
	}
	previous := audit.Genesis()
	for i, d := range stored {
		entry := audit.Entry{Actor: d.Actor, Target: d.Target, Action: d.Action, Outcome: d.Outcome, At: d.At, RequestID: d.RequestID}
		link, err := audit.NewLink(int64(i+1), entry, previous)
		if err != nil || d.Seq != link.Seq || d.PrevHash != hex.EncodeToString(previous[:]) || d.Hash != hex.EncodeToString(link.Hash[:]) {
			t.Fatalf("cadena inválida en posición %d, err=%v", i+1, err)
		}
		if !d.CreatedAt.Equal(d.At) || !d.UpdatedAt.Equal(d.At) {
			t.Fatalf("marcas técnicas inconsistentes en posición %d", i+1)
		}
		previous = link.Hash
	}
}

func requireCode(t *testing.T, err error, code int) {
	t.Helper()
	var serverErr drv.ServerError
	if !errors.As(err, &serverErr) || !serverErr.HasErrorCode(code) {
		t.Errorf("error = %v, se esperaba el código MongoDB %d", err, code)
	}
}
