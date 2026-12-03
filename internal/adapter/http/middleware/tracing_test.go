package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// tracedRouter arma RequestID → Tracing → Logging → chi con un proveedor de
// prueba que graba los spans.
func tracedRouter(t *testing.T) (http.Handler, *tracetest.SpanRecorder, *bytes.Buffer) {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	prevTP, prevProp := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTracerProvider(prevTP); otel.SetTextMapPropagator(prevProp) })

	var logs bytes.Buffer
	r := chi.NewRouter()
	r.Use(RequestID, Tracing(), Logging(slog.New(slog.NewJSONHandler(&logs, nil))))
	r.Get("/api/v1/items/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	r.Get("/boom", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	return r, rec, &logs
}

const clientTrace = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"

func TestTracingAcceptsAndReturnsTraceparent(t *testing.T) { // RF-06, RF-08, CA-05
	h, rec, logs := tracedRouter(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/items/6730f1c2a9b3e4d5f6a7b8c9?email=ana@example.com", nil)
	req.Header.Set("traceparent", clientTrace)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)

	tp := res.Header().Get("traceparent")
	if !strings.HasPrefix(tp, "00-4bf92f3577b34da6a3ce929d0e0e4736-") || tp == clientTrace {
		t.Errorf("traceparent de respuesta = %q (misma traza, span nuevo)", tp)
	}
	spans := rec.Ended()
	if len(spans) != 1 || spans[0].Name() != "GET /api/v1/items/{id}" {
		t.Fatalf("spans = %v", spans)
	}
	// El log de la petición lleva traceId y spanId.
	if !strings.Contains(logs.String(), `"route":"/api/v1/items/{id}"`) {
		t.Errorf("el log debe llevar el patrón de la ruta: %s", logs.String())
	}
	if !strings.Contains(logs.String(), `"traceId":"4bf92f3577b34da6a3ce929d0e0e4736"`) || !strings.Contains(logs.String(), `"spanId":"`) {
		t.Errorf("log = %s", logs.String())
	}
	// CA-08: el span no lleva el id de la ruta, la query ni el correo.
	for _, kv := range spans[0].Attributes() {
		v := kv.Value.String()
		if strings.Contains(v, "6730f1c2") || strings.Contains(v, "ana@example.com") || strings.Contains(v, "email=") {
			t.Errorf("atributo con datos: %s=%s", kv.Key, v)
		}
	}

	// Sin traceparent (o inválido): traza nueva.
	for _, hdr := range []string{"", "basura", "00-00000000000000000000000000000000-00f067aa0ba902b7-01"} {
		req = httptest.NewRequest(http.MethodGet, "/api/v1/items/x", nil)
		if hdr != "" {
			req.Header.Set("traceparent", hdr)
		}
		res = httptest.NewRecorder()
		h.ServeHTTP(res, req)
		got := res.Header().Get("traceparent")
		if len(got) != len(clientTrace) || strings.Contains(got, "00000000000000000000000000000000") {
			t.Errorf("traceparent nuevo con %q = %q", hdr, got)
		}
	}
}

func TestTracingMarksServerErrors(t *testing.T) { // CA-06
	h, rec, _ := tracedRouter(t)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/boom", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/no-existe", nil))
	spans := rec.Ended()
	if len(spans) != 2 || spans[0].Status().Code != codes.Error {
		t.Fatalf("5xx debe marcar error: %v", spans)
	}
	if spans[1].Status().Code == codes.Error || spans[1].Name() != "GET desconocida" {
		t.Errorf("404 = %s %v", spans[1].Name(), spans[1].Status())
	}
}
