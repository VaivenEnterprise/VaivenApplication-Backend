# Tareas 019 — Identidad fuerte

**Estado:** propuestas, pendientes de revisión de BE-A y aprobación. Ejecutar en orden de dependencias y dividir cualquier cambio que exceda los archivos previstos antes de implementarlo.

- [x] **T001 Publicar el contrato.** BE-A. Archivos: `api/paths/auth.yaml`, `api/openapi.yaml`. Depende de la aprobación y las decisiones de contrato del plan §3. Validar OpenAPI, rutas nuevas, respuesta del segundo paso y el 401 de reautenticación. RF-23 y CA-16.
- [x] **T002 Añadir banderas y configuración del factor.** BE-A con BE-B. Archivos previstos: `internal/config/identity.go`, `internal/config/identity_test.go`, `.env.example`. Depende de T001. Verificar banderas apagadas por omisión y configuración inválida rechazada al habilitar MFA. RF-02 y RF-21.
- [x] **T003 Implementar reglas de TOTP y recuperación.** BE-A. Archivos previstos: `internal/auth/domain/mfa.go`, `internal/auth/domain/mfa_test.go`. Depende de T002. Verificar paso de 30 s, tolerancia de ±1, generación de material de recuperación y ausencia de secretos en errores. RF-01 a RF-04 y CA-03.
- [x] **T004 Persistir factores y consumos atómicos.** BE-A con modelador MongoDB. Archivos previstos: `internal/auth/adapter/mongo/mfa_repo.go`, `internal/auth/adapter/mongo/mfa_schema.go`, `internal/auth/adapter/mongo/mfa_integration_test.go`. Depende de T003. Verificar que dos réplicas solo consumen una vez el mismo paso o código y que el almacenamiento conserva material cifrado y hashes según la spec. CA-02 y CA-05.
- [x] **T005 Implementar enrolamiento y login con segundo factor.** BE-A. Archivos previstos: `internal/auth/usecase/mfa.go`, `internal/auth/usecase/mfa_test.go`, `internal/auth/usecase/login.go`. Depende de T004. Probar activación, bloqueo del login administrativo sin MFA, desactivación limitada y compatibilidad del login anterior. CA-01, CA-04 y CA-15.
- [x] **T006 Exponer rutas de MFA y enrolamiento inicial de administración.** BE-A. Archivos previstos: `internal/auth/adapter/http/mfa.go`, `internal/auth/adapter/http/mfa_test.go`, `cmd/admin/create_admin.go`. Depende de T005. Probar que el enrolamiento inicial carece de permisos administrativos y que el secreto se entrega una sola vez. RF-06 y CA-01.
- [ ] **T007 Implementar prueba reciente ligada a la sesión.** BE-A. Archivos previstos: `internal/auth/usecase/step_up.go`, `internal/auth/usecase/step_up_test.go`, `internal/auth/adapter/http/step_up.go`. Depende de T005. Verificar expiración, invalidación y que una prueba de otra sesión no funcione. RF-09 a RF-12 y CA-07.
- [ ] **T008 Aplicar la prueba reciente a cuenta.** BE-A. Archivos previstos: `internal/auth/adapter/http/handler.go`, `internal/auth/adapter/http/step_up_account_test.go`. Depende de T007. Verificar el 401 antes de invocar el caso de uso y éxito tras la prueba reciente en los flujos de cuenta definidos en T001. CA-06.
- [ ] **T009 Aplicar la prueba reciente a pagos, sanciones e incidencias.** BE-A con los dueños. Archivos previstos: handlers de pagos, sanciones e incidencias, por confirmar en T001. Dividir por módulo y añadir la prueba adecuada antes de implementar. Depende de T007. Verificar ausencia de efectos sin prueba y obligatoriedad de TOTP para administración. CA-06 y CA-08.
- [ ] **T010 Implementar revocación y vencimiento absoluto por familia.** BE-A. Archivos previstos: `internal/auth/usecase/sessions.go`, `internal/auth/usecase/refresh.go`, `internal/auth/usecase/sessions_test.go`. Depende de T004 y de la transición de sesiones previas aprobada. Verificar 30 días absolutos y revocación selectiva en ≤ 60 s. CA-09 y CA-10.
- [ ] **T011 Exponer administración de sesiones y aviso push.** BE-A con BE-B. Archivos previstos: `internal/auth/adapter/http/sessions.go`, `internal/auth/adapter/http/sessions_test.go`, `internal/auth/usecase/session_notify.go`. Depende de T010 y de la definición de dispositivo nuevo. Verificar que el listado no exponga tokens ni IP completa y que el alta de dispositivo avise por el puerto existente. CA-09 y CA-11.
- [ ] **T012 Implementar bloqueo progresivo de credenciales.** BE-A con BE-B. Archivos previstos: `internal/auth/usecase/login_limits.go`, `internal/auth/usecase/login_limits_test.go`, adaptador de Redis que se identifique al aprobar los umbrales. Depende de T005. Verificar 429 uniforme, fallback local y ausencia de bypass durante el bloqueo. CA-12.
- [ ] **T013 Aplicar lista local de contraseñas.** BE-A. Archivos previstos: `internal/auth/domain/password_policy.go`, `internal/auth/domain/password_policy_test.go`, lista local con licencia validada. Depende de T001 y del origen aprobado. Probar membresía y consumo desde registro y cambio. Si el cableado requiere editar rutas adicionales, dividirlo antes de escribir código. RF-17 y CA-13.
- [ ] **T014 Hacer la revisión de eventos y compatibilidad.** BE-B con BE-A y móvil. Archivos previstos: `internal/auth/adapter/http/identity_events_test.go`, informe de evidencia de staging. Depende de T006 a T013. Verificar eventos sin valores sensibles, cobertura ≥ 80 %, p95 con y sin controles y regresión de la app con banderas apagadas. CA-14 a CA-16 y RNF-05.
- [ ] **T015 Verificar el despliegue de staging.** DevOps con BE-A y BE-B. Archivos: informe de evidencia y `memoria.md`. Depende de T014. Verificar banderas por separado, recuperación de administración, rotación de clave, reversión y pruebas móviles antes de solicitar activación en producción. Art. XIII.5.

---

## Anexo — Fase 1 (MFA TOTP) implementada

T001 a T006 de arriba quedan cubiertas por estas tareas de la rama `feat/SPEC-19-Fase-1`.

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
