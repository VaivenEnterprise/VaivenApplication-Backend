package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// spansIn lee las líneas trace_span del log.
func spansIn(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("línea no JSON: %q", line)
		}
		if m["msg"] == "trace_span" {
			out = append(out, m)
		}
	}
	return out
}

func newProvider(ratio float64) (*sdktrace.TracerProvider, *bytes.Buffer, *TailProcessor) {
	var buf bytes.Buffer
	p := NewTailProcessor(Config{SampleRatio: ratio, SlowThreshold: time.Second, Log: slog.New(slog.NewJSONHandler(&buf, nil))})
	return sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(p)), &buf, p
}

func TestTailSamplingKeepsErrorsAndSlowTraces(t *testing.T) { // RF-07, CA-06
	tp, buf, _ := newProvider(0)
	tr := tp.Tracer("t")
	ctx := context.Background()

	// Normal y rápida: con ratio 0 no se guarda nada.
	root, child := startPair(ctx, tr)
	child.End()
	root.End()
	if got := spansIn(t, buf); len(got) != 0 {
		t.Fatalf("traza normal guardada: %v", got)
	}

	// Con error en la raíz: se guarda completa (hijo y raíz).
	root, child = startPair(ctx, tr)
	child.End()
	root.SetStatus(codes.Error, "")
	root.End()
	got := spansIn(t, buf)
	if len(got) != 2 || got[0]["parentSpanId"] != got[1]["spanId"] || got[1]["status"] != "error" || got[0]["traceId"] != got[1]["traceId"] {
		t.Fatalf("traza con error = %v", got)
	}

	// Lenta: más de SlowThreshold.
	buf.Reset()
	start := time.Now()
	_, slow := tr.Start(ctx, "lenta", trace.WithTimestamp(start), trace.WithSpanKind(trace.SpanKindServer))
	slow.End(trace.WithTimestamp(start.Add(2 * time.Second)))
	if got := spansIn(t, buf); len(got) != 1 || got[0]["durationMs"].(float64) < 2000 {
		t.Fatalf("traza lenta = %v", got)
	}
}

func startPair(ctx context.Context, tr trace.Tracer) (trace.Span, trace.Span) {
	ctx, root := tr.Start(ctx, "GET /x", trace.WithSpanKind(trace.SpanKindServer))
	_, child := tr.Start(ctx, "mongodb find")
	return root, child
}

func TestTailSamplingRatio(t *testing.T) {
	tp, buf, _ := newProvider(1)
	_, s := tp.Tracer("t").Start(context.Background(), "x")
	s.End()
	if len(spansIn(t, buf)) != 1 {
		t.Fatal("ratio 1 guarda todo")
	}
	// ratioKeep es determinista y cercano a la fracción.
	kept := 0
	rng := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		var id trace.TraceID
		for i := range id {
			id[i] = byte(rng.UintN(256))
		}
		if ratioKeep(id, 0.05) {
			kept++
		}
		again := id
		if keep := ratioKeep(again, 0.05); keep != ratioKeep(id, 0.05) {
			t.Fatal("no determinista")
		}
	}
	if kept < 800 || kept > 1200 {
		t.Errorf("guardadas %d de 20000 con 5 %%", kept)
	}
	var id trace.TraceID
	if ratioKeep(id, 0) || !ratioKeep(id, 1) {
		t.Error("extremos 0 y 1")
	}
}

func TestTailProcessorBoundsMemory(t *testing.T) {
	tp, _, p := newProvider(0)
	tr := tp.Tracer("t")
	ctx, root := tr.Start(context.Background(), "raíz")
	for range maxSpansPerTrace + 10 {
		_, c := tr.Start(ctx, "hijo")
		c.End()
	}
	p.mu.Lock()
	n := len(p.pending[root.SpanContext().TraceID()])
	p.mu.Unlock()
	if n != maxSpansPerTrace {
		t.Errorf("hijos en espera = %d, máximo %d", n, maxSpansPerTrace)
	}
	root.End()
	p.mu.Lock()
	left := len(p.pending)
	p.mu.Unlock()
	if left != 0 {
		t.Error("al terminar la raíz no debe quedar nada en espera")
	}
	_ = p.ForceFlush(context.Background())
	_ = p.Shutdown(context.Background())
}

func TestSetupInstallsGlobals(t *testing.T) {
	var buf bytes.Buffer
	shutdown := Setup(Config{SampleRatio: 2, Log: slog.New(slog.NewJSONHandler(&buf, nil))})
	t.Cleanup(func() { _ = shutdown(context.Background()) })
	if err := shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	shutdown = Setup(Config{SampleRatio: -1})
	_ = shutdown(context.Background())
}

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTransportTracesOutgoingCalls(t *testing.T) { // RF-06, RF-09
	tp, buf, _ := newProvider(1)
	tr := tp.Tracer("t")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("traceparent") != "" {
			t.Error("no se envía traceparent a terceros")
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	// Sin traza: pasa directo, sin spans.
	client := &http.Client{Transport: Transport{Base: http.DefaultTransport}}
	res, err := client.Get(srv.URL + "/secreto?token=abc")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()

	ctx, root := tr.Start(context.Background(), "raíz", trace.WithSpanKind(trace.SpanKindServer))
	// El Transport usa el tracer global: se crea el span con el proveedor de prueba.
	setGlobal(t, tp)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/secreto?token=abc", nil)
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	root.End()
	out := buf.String()
	if !strings.Contains(out, `"http.response.status_code":"502"`) || !strings.Contains(out, `"status":"error"`) {
		t.Errorf("span saliente = %s", out)
	}
	if strings.Contains(out, "secreto") || strings.Contains(out, "token") {
		t.Errorf("el span no debe llevar ruta ni query: %s", out)
	}

	// Error de transporte.
	failing := Transport{Base: rtFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("caído") })}
	ctx, root = tr.Start(context.Background(), "raíz2")
	req, _ = http.NewRequestWithContext(ctx, http.MethodGet, "https://api.example.test/x", nil)
	if _, err := failing.RoundTrip(req); err == nil {
		t.Error("debe propagar el error")
	}
	root.End()
	if w, ok := WrapTransport(nil).(Transport); !ok || w.Base != http.DefaultTransport {
		t.Error("WrapTransport(nil) usa DefaultTransport")
	}
}
