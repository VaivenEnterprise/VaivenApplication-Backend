package mongodb

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/event"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestTracingMonitor(t *testing.T) { // spec 027, RF-06, RF-09
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { otel.SetTracerProvider(prev) })
	m := TracingMonitor()

	cmd := func(name string, doc bson.D) *event.CommandStartedEvent {
		raw, _ := bson.Marshal(doc)
		return &event.CommandStartedEvent{Command: raw, CommandName: name, DatabaseName: "vaiven", RequestID: int64(len(rec.Ended()) + 100)}
	}
	// Sin petición trazada: no hay span.
	m.Started(context.Background(), cmd("find", bson.D{{Key: "find", Value: "users"}}))
	if len(rec.Started()) != 0 {
		t.Fatal("sin traza no se crean spans")
	}

	ctx, root := tp.Tracer("t").Start(context.Background(), "petición")
	ev := cmd("find", bson.D{{Key: "find", Value: "users"}, {Key: "filter", Value: bson.D{{Key: "email", Value: "ana@example.com"}}}})
	m.Started(ctx, ev)
	m.Succeeded(ctx, &event.CommandSucceededEvent{CommandFinishedEvent: event.CommandFinishedEvent{RequestID: ev.RequestID, CommandName: "find"}})
	fail := cmd("insert", bson.D{{Key: "insert", Value: "items"}})
	fail.RequestID = 999
	m.Started(ctx, fail)
	m.Failed(ctx, &event.CommandFailedEvent{CommandFinishedEvent: event.CommandFinishedEvent{RequestID: 999, CommandName: "insert"}})
	m.Started(ctx, cmd("hello", bson.D{{Key: "hello", Value: 1}}))
	m.Started(ctx, cmd("ping", bson.D{{Key: "ping", Value: 1}}))
	m.Started(ctx, cmd("getMore", bson.D{{Key: "getMore", Value: int64(5)}}))
	root.End()

	ended := rec.Ended()
	if len(ended) != 3 { // find, insert y la raíz; getMore sigue abierto, hello y ping se omiten
		t.Fatalf("spans terminados = %d", len(ended))
	}
	find := ended[0]
	if find.Name() != "mongodb find" || find.Parent().SpanID() != root.SpanContext().SpanID() {
		t.Errorf("span de find = %s", find.Name())
	}
	got := map[string]string{}
	for _, kv := range find.Attributes() {
		got[string(kv.Key)] = kv.Value.String()
	}
	if got["db.collection.name"] != "users" || got["db.operation.name"] != "find" || got["db.system"] != "mongodb" {
		t.Errorf("atributos = %v", got)
	}
	for _, v := range got {
		if v == "ana@example.com" {
			t.Error("el span no lleva valores del filtro")
		}
	}
	if ended[1].Status().Code != codes.Error {
		t.Error("un comando fallido marca error")
	}
	// Un comando sin colección de texto no pone db.collection.name.
	if collectionOf(cmd("getMore", bson.D{{Key: "getMore", Value: int64(5)}})) != "" {
		t.Error("getMore no tiene colección de texto")
	}
	if collectionOf(&event.CommandStartedEvent{}) != "" {
		t.Error("comando vacío")
	}
}
