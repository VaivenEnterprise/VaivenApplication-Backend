# Tareas 027 — Controles gratuitos pendientes (backend)

- **Estado:** aprobada el 2026-12-02 · Rama `feat/SPEC-27-Fase-1` (fase 1) y `feat/SPEC-27-Fase-2` (fase 2).

## Fase 1 — Alerta de autenticación

- [x] **T001** Eventos `ratelimit.blocked` en los límites por cuenta y por identidad, con pruebas
- [x] **T002** Regla de Azure y evaluador de Actions con el criterio nuevo, con pruebas
- [x] **T003** PR de la fase 1 (#196)
- [x] **T004** Aplicar la regla en Azure y prueba real en staging (CA-03)
  - Hecho (2026-12-03): módulo `ha-observability` aplicado (despliegue `vaiven-observability`, what-if sin borrados: 1 nuevo, el workbook). Prueba: 12 logins fallidos con un correo inexistente contra staging a las 00:33:13 UTC → 10 `auth.login_failed` y 2 `ratelimit.blocked` (`auth`) en Log Analytics a las 00:35 → `vaiven-alert-auth` en estado **Fired** a las 00:42:48 UTC (aviso por correo al grupo `vaiven-alerts`).

## Fase 2 — Trazas y métricas

- [x] **T005** Telemetría OpenTelemetry con exportador a `slog` y muestreo
- [x] **T006** Middleware de trazas, `traceparent` y spans de Mongo, Redis y HTTP saliente
- [x] **T007** Workbook RED y alerta de lentitud en Bicep
- [x] **T008** PR de la fase 2 (#197) y aplicación en Azure (DCR, regla de 5xx con lentitud y workbook aplicados el 2026-12-03; las trazas de la API se activan al desplegar el código)
