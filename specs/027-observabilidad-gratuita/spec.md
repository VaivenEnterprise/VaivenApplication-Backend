# Spec 027 — Controles gratuitos pendientes: alerta de autenticación, trazas y métricas (backend)

- **Dueño sugerido:** BE-B (observabilidad, spec 024 fase 3) con `devops-mcp` para Azure.
- **Depende de:** 018 (eventos C-02 y alertas), 024 (Log Analytics, alertas y Key Vault) — desplegadas.
- **Prioridad:** P1 · **Constitución:** v2.0.0 · **Estado:** **Aprobada** por la persona responsable el 2026-12-02 · **Fecha:** 2026-12-02
- **Costo:** cero. Todo cabe en la capa gratuita de Log Analytics (tope diario 0,15 GB, ya configurado) y en Azure Monitor (alertas de consulta y workbooks sin costo adicional dentro de la cuota).

## 1. Objetivo y por qué

En la evaluación DevSecOps del 2026-12-02 quedaron **dos controles de costo cero pendientes** (20/21):

1. **La alerta de autenticación nunca se dispara.** La regla `vaiven-alert-auth` exige 30 `auth.login_failed` en 15 minutos, pero el límite por IP (10/min) y por cuenta (20 por 15 min) frena antes el ataque, y los intentos frenados (429) no generan ningún evento de seguridad. Un ataque de fuerza bruta queda bloqueado, pero en silencio. En la prueba del 2026-12-01, 36 intentos no dispararon la alerta.
2. **No hay trazas ni métricas de la aplicación.** Existen logs JSON por petición (`request`: método, ruta, estado, duración, `requestId`) en Log Analytics, pero no hay métricas de latencia y errores por ruta, ni alerta de lentitud, ni trazas con identificador W3C que unan una petición con sus llamadas a MongoDB, Redis y servicios externos.

## 2. Requisitos

### Fase 1 — Alerta de autenticación que sí se dispara

- **RF-01 Evento del límite.** Los límites por IP de autenticación ya registran `security_event` `ratelimit.blocked` con categoría `auth`, `auth-mfa` o `auth-email-*`. Faltan los dos límites propios del módulo: el **por cuenta** del login y el **por identidad** de las rutas de correo, que responden 429 sin evento. Registrarán el mismo `ratelimit.blocked` con categorías `auth-account` y `auth-email-identity` y el sujeto de siempre (IP truncada, `middleware.ClientSubject`), sin correo ni id de cuenta (Art. VI.5).
- **RF-02 Regla nueva.** La alerta se dispara en 15 minutos si: `auth.login_failed` + `mfa.failed` ≥ **10**, **o** `ratelimit.blocked` de categoría `auth*` ≥ **5**, **o** cualquier `auth.refresh_reuse`. Se aplica en `infra/modules/ha-observability.bicep` (regla de Azure) y en el evaluador de GitHub Actions (`scripts/alert-scan.sh` y `scripts/security-alerts.mjs`, alerta A2).
- **RF-03 Prueba real.** Tras aplicarla, una ráfaga controlada de 12 logins fallidos contra **staging** con una cuenta de prueba dispara la alerta y llega el correo del grupo de acción. Se registra la evidencia (hora, sin datos personales).

### Fase 2 — Métricas y trazas (OpenTelemetry) sin costo

- **RF-04 Métricas RED.** Un **workbook** de Azure Monitor (en Bicep, gratuito) con, por ruta y entorno: peticiones (estimadas), errores 5xx, peticiones lentas, latencia p50/p95/p99, su evolución cada 15 min y las últimas trazas con error. La DCR conserva de los logs `request` los 5xx, los lentos (≥ 1 500 ms) y una **muestra fija de 1 en 16** (`requestId` terminado en 0): los percentiles se calculan solo con la muestra (sin sesgo) y el total se estima ×16. El log `request` lleva además el patrón de la ruta (`route`).
- **RF-05 Alerta de lentitud.** La regla de 5xx (`vaiven-alert-5xx`) se dispara también con **10 o más peticiones de 1 500 ms o más** en 15 minutos. Se suma a la regla existente para no pagar una tercera regla de registros. **Hallazgo corregido:** la transformación anterior de la DCR filtraba con `has "status":5`, que no coincide con «503» (`has` busca términos completos), así que se descartaban también los 5xx y la alerta de errores nunca tenía datos; ahora compara el código numérico.
- **RF-06 Trazas.** La API usa **OpenTelemetry** (`otel`, `otel/sdk`, `otelhttp`): cada petición abre un span con `traceparent` W3C (acepta el del cliente si es válido, si no genera uno) y crea spans hijos para MongoDB, Redis y las llamadas HTTP salientes (Cloudinary, Content Safety, IA, SMTP). Cada línea de log lleva `traceId` y `spanId`.
- **RF-07 Exportación sin costo.** Los spans se exportan como **líneas JSON en el log** (exportador propio sobre `slog`), con muestreo: **100 % de las peticiones con error o lentas (> 1 500 ms)** y **5 % del resto**, para no pasar el tope diario de 0,15 GB. Sin colector, sin contenedor extra y sin servicio de pago.
- **RF-08 Respuesta.** La API devuelve `traceparent` en la respuesta para que la app pueda reportar el identificador en un error.
- **RF-09 Privacidad.** Los spans no llevan cuerpos, query strings, correos, tokens ni ids de cuenta en claro (Art. VI.5); las rutas se registran con su patrón (`/api/v1/items/{id}`), no con el valor.

## 3. Criterios de aceptación

| # | Criterio |
|---|---|
| CA-01 | 5 respuestas 429 de autenticación en 15 min (por IP, por cuenta o por identidad) generan 5 eventos `ratelimit.blocked` de categoría `auth*` y disparan la alerta. |
| CA-02 | 10 logins fallidos (sin llegar al 429) disparan la alerta; 9 no. |
| CA-03 | La prueba real en staging (RF-03) llega por correo. |
| CA-04 | El workbook muestra p50/p95/p99, errores y lentas por ruta en staging y producción; la DCR conserva 5xx, lentas y la muestra (validado con datos de ejemplo en Log Analytics). |
| CA-05 | Una petición con `traceparent` válido conserva el `traceId`; una sin él recibe uno nuevo; ambos aparecen en el log y en la respuesta. |
| CA-06 | Una petición con error 5xx siempre deja su traza completa (incluidos los spans de MongoDB y Redis). |
| CA-07 | La ingesta diaria estimada sigue bajo 0,15 GB con el tráfico actual. |
| CA-08 | Ningún log ni span contiene correos, tokens, query strings ni ids de cuenta en claro (prueba automática). |

## 4. Dependencias nuevas (Art. VIII)

`go.opentelemetry.io/otel`, `go.opentelemetry.io/otel/sdk` y `go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp` (ya están en `go.mod` como indirectas, en v1.44.0 y v0.69.0). Se registran en `plan.md` y `memoria.md` al instalarse. No se agrega instrumentación automática del driver de MongoDB de terceros: los spans de MongoDB y Redis se crean en los adaptadores con la API de `otel`.

## 5. Fuera de alcance

- Application Insights, Grafana o un colector OpenTelemetry (costo o memoria extra en las VM).
- Trazas en la app móvil.
