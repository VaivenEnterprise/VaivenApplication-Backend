package telemetry

import (
	"net/http"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// Transport envuelve un http.RoundTripper para crear un span por cada llamada
// HTTP saliente (Cloudinary, Content Safety, IA, Expo) dentro de una petición
// trazada (spec 027, RF-06). Solo registra método, host y estado: nunca la
// ruta ni la query, que pueden llevar ids o publicIds. No envía traceparent a
// terceros.
type Transport struct{ Base http.RoundTripper }

// WrapTransport devuelve base envuelto (http.DefaultTransport si es nil).
func WrapTransport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return Transport{Base: base}
}

// RoundTrip implementa http.RoundTripper.
func (t Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !trace.SpanContextFromContext(req.Context()).IsValid() {
		return t.Base.RoundTrip(req)
	}
	ctx, span := otel.Tracer("vaiven/http-client").Start(req.Context(), "HTTP "+req.Method+" "+req.URL.Hostname(),
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("http.request.method", req.Method),
			attribute.String("server.address", req.URL.Hostname()),
		))
	defer span.End()
	res, err := t.Base.RoundTrip(req.WithContext(ctx))
	if err != nil {
		span.SetStatus(codes.Error, "transport")
		return nil, err
	}
	span.SetAttributes(attribute.Int("http.response.status_code", res.StatusCode))
	if res.StatusCode >= http.StatusInternalServerError {
		span.SetStatus(codes.Error, "")
	}
	return res, nil
}
