package mongodb

import (
	"context"
	"sync"

	"go.mongodb.org/mongo-driver/v2/event"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// skippedCommands son comandos de mantenimiento del driver que no aportan a la
// traza de una petición (y llevan credenciales en el caso de SASL).
var skippedCommands = map[string]bool{
	"hello": true, "isMaster": true, "ismaster": true, "saslStart": true, "saslContinue": true,
	"endSessions": true, "killCursors": true, "buildInfo": true, "ping": true,
}

// TracingMonitor crea un span por comando de MongoDB dentro de una petición
// trazada (spec 027, RF-06). Solo registra el nombre del comando, la base y la
// colección: nunca filtros, documentos ni valores (RF-09). Fuera de una
// petición trazada (trabajos en segundo plano) no crea spans.
func TracingMonitor() *event.CommandMonitor {
	var spans sync.Map // RequestID → trace.Span
	tracer := otel.Tracer("vaiven/mongodb")
	end := func(id int64, failed bool) {
		if v, ok := spans.LoadAndDelete(id); ok {
			span := v.(trace.Span)
			if failed {
				span.SetStatus(codes.Error, "")
			}
			span.End()
		}
	}
	return &event.CommandMonitor{
		Started: func(ctx context.Context, e *event.CommandStartedEvent) {
			if skippedCommands[e.CommandName] || !trace.SpanContextFromContext(ctx).IsValid() {
				return
			}
			attrs := []attribute.KeyValue{
				attribute.String("db.system", "mongodb"),
				attribute.String("db.operation.name", e.CommandName),
				attribute.String("db.namespace", e.DatabaseName),
			}
			if coll := collectionOf(e); coll != "" {
				attrs = append(attrs, attribute.String("db.collection.name", coll))
			}
			_, span := tracer.Start(ctx, "mongodb "+e.CommandName,
				trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(attrs...))
			spans.Store(e.RequestID, span)
		},
		Succeeded: func(_ context.Context, e *event.CommandSucceededEvent) { end(e.RequestID, false) },
		Failed:    func(_ context.Context, e *event.CommandFailedEvent) { end(e.RequestID, true) },
	}
}

// collectionOf devuelve la colección del comando: en find, insert, update,
// aggregate, etc. es el valor (texto) del primer elemento.
func collectionOf(e *event.CommandStartedEvent) string {
	el, err := e.Command.IndexErr(0)
	if err != nil {
		return ""
	}
	if s, ok := el.Value().StringValueOK(); ok && len(s) <= 64 {
		return s
	}
	return ""
}
