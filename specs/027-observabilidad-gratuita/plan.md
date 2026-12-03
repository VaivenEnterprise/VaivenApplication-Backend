# Plan 027 — Controles gratuitos pendientes (backend)

- **Spec:** `spec.md` · **Estado:** aprobada el 2026-12-02 · **Constitución:** v2.0.0

## Fase 1 — Alerta de autenticación

| Lugar | Cambio |
|---|---|
| `internal/auth/adapter/http/handler.go` y `email.go` | Al responder 429 por cuenta o por identidad: `middleware.LogSecurityEvent(…, "ratelimit.blocked", "blocked", "medium", "auth-account" / "auth-email-identity", middleware.ClientSubject(r))` |
| `infra/modules/ha-observability.bicep` | Consulta de `vaiven-alert-auth`: `fallidos = login_failed + mfa.failed ≥ 10`, `bloqueos = ratelimit.blocked con "category":"auth… ≥ 5`, `reutilizados ≥ 1` |
| `scripts/alert-scan.sh` y `scripts/security-alerts.mjs` | Mismo criterio en A2 (`loginFail` ≥ 10 sumando `mfa.failed`, `authLimited` ≥ 5) |
| Azure | `az deployment group create` del módulo de observabilidad (what-if primero), con aprobación |

## Fase 2 — Trazas y métricas

| Lugar | Cambio |
|---|---|
| `internal/platform/telemetry` (nuevo) | Proveedor de trazas OpenTelemetry con muestreo por cola propio (todo error o > 1 500 ms; 5 % del resto) y exportador a `slog` (`msg":"trace_span"`) |
| `internal/adapter/http/middleware/tracing.go` | Span por petición con `otelhttp`-compatible propagación W3C; `traceparent` en la respuesta; `traceId`/`spanId` en el log `request` |
| Adaptadores Mongo/Redis/HTTP saliente | Spans hijos con `otel.Tracer` (sin datos personales) |
| `infra/modules/ha-observability.bicep` | Workbook RED (KQL sobre `request`) y regla de p95 > 1 500 ms |

## Dependencias nuevas

`go.opentelemetry.io/otel`, `otel/sdk` y `otel/trace` (v1.44.0, ya indirectas). Se registran en `memoria.md`.

## Pruebas

Unitarias de eventos 429, del evaluador Node, del muestreo y del exportador; verificadores de Bicep; prueba real de la alerta en staging.
