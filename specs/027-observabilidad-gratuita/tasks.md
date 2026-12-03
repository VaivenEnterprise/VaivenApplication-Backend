# Tareas 027 — Controles gratuitos pendientes (backend)

- **Estado:** aprobada el 2026-12-02 · Rama `feat/SPEC-27-Fase-1` (fase 1) y `feat/SPEC-27-Fase-2` (fase 2).

## Fase 1 — Alerta de autenticación

- [x] **T001** Eventos `ratelimit.blocked` en los límites por cuenta y por identidad, con pruebas
- [x] **T002** Regla de Azure y evaluador de Actions con el criterio nuevo, con pruebas
- [ ] **T003** PR de la fase 1
- [ ] **T004** Aplicar la regla en Azure y prueba real en staging (CA-03)

## Fase 2 — Trazas y métricas

- [ ] **T005** Telemetría OpenTelemetry con exportador a `slog` y muestreo
- [ ] **T006** Middleware de trazas, `traceparent` y spans de Mongo, Redis y HTTP saliente
- [ ] **T007** Workbook RED y alerta de lentitud en Bicep
- [ ] **T008** PR de la fase 2 y aplicación en Azure
