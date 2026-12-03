package redis

import (
	"context"
	"errors"
	"net"
	"testing"

	goredis "github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestTracingHook(t *testing.T) { // spec 027, RF-06, RF-09
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { otel.SetTracerProvider(prev) })
	h := tracingHook{}
	ok := func(context.Context, goredis.Cmder) error { return nil }
	nilErr := func(context.Context, goredis.Cmder) error { return goredis.Nil }
	boom := func(context.Context, goredis.Cmder) error { return errors.New("caído") }
	cmd := goredis.NewStringCmd(context.Background(), "get", "vaiven:staging:secreto")

	// Sin traza: no hay span.
	_ = h.ProcessHook(ok)(context.Background(), cmd)
	if len(rec.Started()) != 0 {
		t.Fatal("sin traza no se crean spans")
	}
	ctx, root := tp.Tracer("t").Start(context.Background(), "petición")
	_ = h.ProcessHook(ok)(ctx, cmd)
	_ = h.ProcessHook(nilErr)(ctx, cmd)
	_ = h.ProcessHook(boom)(ctx, cmd)
	_ = h.ProcessPipelineHook(func(context.Context, []goredis.Cmder) error { return nil })(ctx, []goredis.Cmder{cmd, cmd})
	_ = h.ProcessPipelineHook(func(context.Context, []goredis.Cmder) error { return nil })(context.Background(), nil)
	root.End()

	ended := rec.Ended()
	if len(ended) != 5 {
		t.Fatalf("spans = %d", len(ended))
	}
	if ended[0].Name() != "redis get" || ended[1].Status().Code == codes.Error || ended[2].Status().Code != codes.Error || ended[3].Name() != "redis pipeline" {
		t.Errorf("spans = %s %v %v %s", ended[0].Name(), ended[1].Status(), ended[2].Status(), ended[3].Name())
	}
	for _, s := range ended {
		for _, kv := range s.Attributes() {
			if kv.Value.String() == "vaiven:staging:secreto" {
				t.Error("el span no lleva claves")
			}
		}
	}
	dial := h.DialHook(func(context.Context, string, string) (net.Conn, error) { return nil, nil })
	if _, err := dial(context.Background(), "tcp", "x"); err != nil {
		t.Error(err)
	}
}
