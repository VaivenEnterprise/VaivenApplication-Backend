# Tareas 019 — Identidad fuerte (backend) · Fase 1: MFA TOTP

- **Dueño:** BE-A · **Estado:** Fase 1 aprobada el 2026-11-29 (spec §10); implementada en la rama `feat/SPEC-19-Fase-1`.
- Solo se listan las tareas de la Fase 1. *Step-up*, sesiones por dispositivo, bloqueo progresivo y contraseñas filtradas quedan en Borrador y no tienen tareas todavía.
- Cada tarea con código termina con `make fmt lint test` y la integración del paquete en verde.

- [x] **T001** Contrato primero (Art. IV.6, XII.2)
  - Archivos: `api/paths/auth.yaml`, `api/openapi.yaml` (0.13.0), `internal/adapter/http/docs/openapi.yaml` (empaquetado)
  - Aceptación: `make lint-api` válido; `POST /auth/login/mfa`, `POST|DELETE /me/mfa/totp`, `POST /me/mfa/totp/confirm`; `MfaChallenge`; `User.mfaEnabled`; el 403 de `/admin/*` documentado sin código de error nuevo
  - Refs: CA-16

- [x] **T002** Dominio: TOTP y códigos de recuperación
  - Archivos: `internal/auth/domain/{totp.go, mfa.go}` y `totp_test.go`
  - Aceptación: vectores de RFC 6238 (SHA-1) pasan; ventana ±1 sí, ±2 no; URI `otpauth://`; 10 códigos de 80 bits con hash; errores de dominio sin código nuevo
  - Refs: RF-01, RF-03, RF-04 · CA-03

- [x] **T003** Cifrado en reposo y claim `amr`
  - Archivos: `internal/platform/security/{mfacrypto.go, jwt.go}` y pruebas
  - Aceptación: AES-256-GCM ligado a la cuenta; rotación con llave anterior; el JWT emite y valida `amr`
  - Refs: RF-02, RNF-04

- [x] **T004** Configuración
  - Archivos: `internal/config/auth.go`, `mfa_test.go`, `.env.example`, `deploy/.env.example`, `deploy/production/.env.example`
  - Aceptación: `MFA_ENCRYPTION_KEY` (≥ 32, distinta del JWT, obligatoria en staging/production y con la bandera), `MFA_ENCRYPTION_KEY_PREVIOUS`, `MFA_REQUIRED_FOR_ADMIN` (true en staging/production), `MFA_ATTEMPTS_PER_ACCOUNT`; nada se imprime
  - Refs: RF-02, RF-21

- [x] **T005** Persistencia en MongoDB
  - Archivos: `internal/auth/adapter/mongo/{mfa_repo.go, user_repo.go, refresh_repo.go, schema.go}`
  - Aceptación: operaciones atómicas (anti-replay, `$pull` de recuperación y de `mfaToken`); validador `$jsonSchema` con campos opcionales sin `null`; `Deactivate` quita `mfa`
  - Refs: RF-03, RNF-02 · Art. XIV.2

- [x] **T006** Casos de uso
  - Archivos: `internal/auth/usecase/{mfa.go, login.go, refresh.go, service.go, ports.go}` y `mfa_test.go`
  - Aceptación: enrolar (con contraseña), confirmar, desactivar, segundo paso del login; refresh conserva `otp`; replay y concurrencia; 5 códigos erróneos consumen el `mfaToken`; límite por cuenta con respaldo local; eventos `mfa.*` sin PII
  - Refs: RF-01 a RF-05, RF-07, RF-08, RF-20 · CA-01, CA-02, CA-05

- [x] **T007** Adaptador HTTP y `RequireRole`
  - Archivos: `internal/auth/adapter/http/{handler.go, routes.go, dto.go, middleware.go}`, `internal/auth/identity.go` y pruebas
  - Aceptación: rutas y límites; `RequireRole(admin, WithMFARequired)` exige `otp` y responde 403 con `details` `mfa`; respuestas sensibles con `no-store`
  - Refs: RF-05, RF-06 · CA-04

- [x] **T008** Cableado y `routes_security_test`
  - Archivos: `cmd/api/main.go`, `cmd/api/routes_security_test.go`, `cmd/api/docs_routes_test.go`
  - Aceptación: las 4 rutas nuevas clasificadas; cotas de 73/64 a 77/67; las 6 rutas `/admin` rechazadas sin `otp`; las rutas de enrolamiento no pasan por `RequireRole`
  - Refs: CA-04, CA-09

- [x] **T009** Integración con MongoDB real
  - Archivos: `internal/auth/adapter/http/mfa_integration_test.go`
  - Aceptación: flujo login → mfa → sesión; admin sin `otp` → 403; recuperación de un solo uso; replay concurrente (1 de N); 429; baja con borrado de `mfa`; sin `null`; contrato validado en cada respuesta
  - Refs: CA-01 a CA-05

- [x] **T010** Documentación y plan de arranque
  - Archivos: `docs/seguridad/mfa-administracion.md`, `docs/seguridad/matriz-018.md`, `docs/seguridad/plan-nivel-bancario.md`, `deploy/production/provision-data.sh`, `tests/pilot/run-local.sh`, `memoria.md`
  - Aceptación: orden para enrolar administradores antes de activar la bandera; rotación de la llave; restablecimiento de una cuenta admin; impacto móvil

- [ ] **T011** Despliegue a staging (Art. XIII)
  - Aceptación: `MFA_ENCRYPTION_KEY` en `/opt/vaiven/staging/.env` (600); primero con `MFA_REQUIRED_FOR_ADMIN=false`; enrolar a las cuentas admin; luego encender la bandera y verificar `/admin/*` con y sin `otp`
  - Agente: `devops-mcp` · Depende de: T001–T010 fusionadas en `develop` y aprobación de la persona dueña
  - **No se hace en esta fase de código.**
