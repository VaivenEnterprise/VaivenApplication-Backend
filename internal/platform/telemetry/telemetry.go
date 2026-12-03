// Package telemetry configura las trazas de OpenTelemetry de la API (spec
// 027, fase 2) sin costo: los spans se escriben como líneas JSON en el log
// («trace_span»), que ya llega a Log Analytics, sin colector ni servicio de
// pago. Un muestreo por traza guarda completas las peticiones con error o
// lentas y una fracción del resto, para no pasar el tope diario de ingesta.
package telemetry

import (
	"context"
	"encoding/binary"
	"log/slog"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// Valores por omisión (spec 027, RF-07).
const (
	DefaultSampleRatio   = 0.05
	DefaultSlowThreshold = 1500 * time.Millisecond
	// maxPendingTraces y maxSpansPerTrace acotan la memoria de los spans que
	// esperan a que termine su raíz para decidir el muestreo.
	maxPendingTraces = 2000
	maxSpansPerTrace = 64
)

// Config configura las trazas.
type Config struct {
	// SampleRatio es la fracción de trazas sin error ni lentitud que se
	// guardan (0 a 1).
	SampleRatio float64
	// SlowThreshold: una traza cuya raíz dura más se guarda siempre.
	SlowThreshold time.Duration
	// Log recibe los spans guardados.
	Log *slog.Logger
}

// Setup instala el proveedor global de trazas y la propagación W3C
// (traceparent). Devuelve la función que lo apaga.
func Setup(cfg Config) func(context.Context) error {
	if cfg.SlowThreshold <= 0 {
		cfg.SlowThreshold = DefaultSlowThreshold
	}
	if cfg.SampleRatio < 0 {
		cfg.SampleRatio = 0
	}
	if cfg.SampleRatio > 1 {
		cfg.SampleRatio = 1
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
		sdktrace.WithSpanProcessor(NewTailProcessor(cfg)),
	)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	return tp.Shutdown
}

// TailProcessor decide al terminar la raíz de cada traza si se guarda
// completa: con error, lenta (más de SlowThreshold) o dentro de SampleRatio
// por su traceId. Los spans hijos esperan en memoria acotada.
type TailProcessor struct {
	cfg     Config
	mu      sync.Mutex
	pending map[trace.TraceID][]sdktrace.ReadOnlySpan
}

// NewTailProcessor crea el procesador.
func NewTailProcessor(cfg Config) *TailProcessor {
	if cfg.SlowThreshold <= 0 {
		cfg.SlowThreshold = DefaultSlowThreshold
	}
	return &TailProcessor{cfg: cfg, pending: map[trace.TraceID][]sdktrace.ReadOnlySpan{}}
}

// OnStart no hace nada.
func (p *TailProcessor) OnStart(context.Context, sdktrace.ReadWriteSpan) {}

// OnEnd guarda el span hasta que termine su raíz y entonces decide.
func (p *TailProcessor) OnEnd(s sdktrace.ReadOnlySpan) {
	id := s.SpanContext().TraceID()
	parent := s.Parent()
	if parent.IsValid() && !parent.IsRemote() {
		// Hijo local: espera a la raíz (con cota de memoria).
		p.mu.Lock()
		spans, ok := p.pending[id]
		if (ok || len(p.pending) < maxPendingTraces) && len(spans) < maxSpansPerTrace {
			p.pending[id] = append(spans, s)
		}
		p.mu.Unlock()
		return
	}
	p.mu.Lock()
	children := p.pending[id]
	delete(p.pending, id)
	p.mu.Unlock()
	if !p.keep(s) {
		return
	}
	for _, c := range children {
		p.export(c)
	}
	p.export(s)
}

// keep aplica el muestreo de la raíz.
func (p *TailProcessor) keep(root sdktrace.ReadOnlySpan) bool {
	if root.Status().Code == codes.Error {
		return true
	}
	if root.EndTime().Sub(root.StartTime()) > p.cfg.SlowThreshold {
		return true
	}
	return ratioKeep(root.SpanContext().TraceID(), p.cfg.SampleRatio)
}

// ratioKeep es determinista por traceId (como TraceIDRatioBased): las mismas
// trazas se guardan en todas las réplicas.
func ratioKeep(id trace.TraceID, ratio float64) bool {
	if ratio <= 0 {
		return false
	}
	if ratio >= 1 {
		return true
	}
	x := binary.BigEndian.Uint64(id[8:16]) >> 1
	return x < uint64(ratio*float64(uint64(1)<<63))
}

// export escribe un span como una línea de log. Solo lleva los atributos que
// la propia API pone (rutas con patrón, códigos, nombres de operación): nunca
// cuerpos, query strings, correos ni tokens (RF-09).
func (p *TailProcessor) export(s sdktrace.ReadOnlySpan) {
	if p.cfg.Log == nil {
		return
	}
	attrs := []slog.Attr{
		slog.String("traceId", s.SpanContext().TraceID().String()),
		slog.String("spanId", s.SpanContext().SpanID().String()),
		slog.String("name", s.Name()),
		slog.String("kind", s.SpanKind().String()),
		slog.Float64("durationMs", float64(s.EndTime().Sub(s.StartTime()).Microseconds())/1000),
		slog.String("status", statusText(s.Status().Code)),
	}
	if s.Parent().IsValid() {
		attrs = append(attrs, slog.String("parentSpanId", s.Parent().SpanID().String()))
	}
	for _, kv := range s.Attributes() {
		attrs = append(attrs, slog.String(string(kv.Key), kv.Value.String()))
	}
	p.cfg.Log.LogAttrs(context.Background(), slog.LevelInfo, "trace_span", attrs...)
}

func statusText(c codes.Code) string {
	if c == codes.Error {
		return "error"
	}
	return "ok"
}

// Shutdown no guarda nada pendiente: las trazas sin raíz terminada se
// descartan.
func (p *TailProcessor) Shutdown(context.Context) error {
	p.mu.Lock()
	p.pending = map[trace.TraceID][]sdktrace.ReadOnlySpan{}
	p.mu.Unlock()
	return nil
}

// ForceFlush no tiene nada que vaciar.
func (p *TailProcessor) ForceFlush(context.Context) error { return nil }

var _ sdktrace.SpanProcessor = (*TailProcessor)(nil)
