package redis

import (
	"context"
	"errors"
	"net"

	goredis "github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// tracingHook crea un span por comando de Redis dentro de una petición
// trazada (spec 027, RF-06). Solo registra el nombre del comando: nunca las
// claves ni los valores (llevan prefijos de cuenta o datos de caché, RF-09).
type tracingHook struct{}

func (tracingHook) DialHook(next goredis.DialHook) goredis.DialHook {
	return func(ctx context.Context, network, addr string) (net.Conn, error) { return next(ctx, network, addr) }
}

func (tracingHook) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		if !trace.SpanContextFromContext(ctx).IsValid() {
			return next(ctx, cmd)
		}
		ctx, span := startRedisSpan(ctx, cmd.Name())
		defer span.End()
		err := next(ctx, cmd)
		markRedisError(span, err)
		return err
	}
}

func (tracingHook) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []goredis.Cmder) error {
		if !trace.SpanContextFromContext(ctx).IsValid() {
			return next(ctx, cmds)
		}
		ctx, span := startRedisSpan(ctx, "pipeline")
		span.SetAttributes(attribute.Int("db.operation.batch.size", len(cmds)))
		defer span.End()
		err := next(ctx, cmds)
		markRedisError(span, err)
		return err
	}
}

func startRedisSpan(ctx context.Context, name string) (context.Context, trace.Span) {
	return otel.Tracer("vaiven/redis").Start(ctx, "redis "+name,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("db.system", "redis"), attribute.String("db.operation.name", name)))
}

// markRedisError marca error salvo «no existe la clave» (goredis.Nil), que es
// un resultado normal de una caché.
func markRedisError(span trace.Span, err error) {
	if err != nil && !errors.Is(err, goredis.Nil) {
		span.SetStatus(codes.Error, "")
	}
}
