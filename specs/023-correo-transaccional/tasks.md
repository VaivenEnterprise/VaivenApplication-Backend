# Tareas 023 — Correo transaccional de cuenta

**Estado** · Implementación autorizada. Ejecutar una tarea a la vez y validar con `make fmt lint test` o su equivalente.

- [x] **T001** Publicar contrato de cuenta por correo
  - Archivos · `api/paths/auth.yaml`, `api/openapi.yaml`, `internal/adapter/http/docs/openapi.yaml` (generado por `make docs-bundle`).
  - Agente · `spec-writer`. Dependencia · aprobación documental.
  - Aceptación · validar OpenAPI con las cuatro rutas, autenticación, errores y campo privado opcional. Dejar el contrato disponible en la PR para la coordinación con móvil. Art. IV y XII.

- [x] **T002** Modelar confirmación y desafío
  - Archivos · `internal/auth/domain/user.go`, `internal/auth/domain/email_challenge.go`, `internal/auth/domain/email_challenge_test.go`.
  - Agente · `dev-go`. Dependencia · T001.
  - Aceptación · `go test ./internal/auth/domain` cubre elegibilidad, vencimiento y límites. Plan §3.

- [x] **T003** Persistir desafíos y aplicar confirmaciones atómicas
  - Archivos · `internal/auth/adapter/mongo/email_challenge_repo.go`, `internal/auth/adapter/mongo/email_challenge_repo_integration_test.go`, `internal/auth/adapter/mongo/schema.go`, `internal/auth/adapter/mongo/schema_test.go`, `internal/auth/adapter/mongo/schema_integration_test.go`.
  - Agente · `modelador-mongo`. Dependencia · T002.
  - Aceptación · la integración Mongo demuestra TTL, compatibilidad y un solo consumo entre confirmaciones concurrentes. Plan §3.

- [x] **T004** Guardar la generación de credenciales y vincular sesiones
  - Archivos · `internal/auth/adapter/mongo/user_repo.go`, `internal/auth/adapter/mongo/refresh_repo.go`, `internal/auth/domain/session.go`.
  - Agente · `modelador-mongo`. Dependencia · T003.
  - Aceptación · el restablecimiento invalida las familias anteriores, las escrituras conservan documentos anteriores y una transacción fallida revierte el cambio. Plan §3.

- [x] **T005** Comprobar la generación al usar una sesión
  - Archivos · `internal/auth/usecase/service.go`, `internal/auth/usecase/refresh.go`, `internal/auth/adapter/http/middleware.go`.
  - Agente · `dev-go`. Dependencia · T004.
  - Aceptación · las pruebas de auth rechazan credenciales previas incluso en una carrera con login o refresh. Plan §3.

- [x] **T005a** Transportar la generación al firmar JWT y construir rutas
  - Archivos · `internal/platform/security/jwt.go`, `internal/platform/security/jwt_issuer_test.go`, `internal/auth/adapter/http/routes.go`.
  - Agente · `dev-go`. Dependencia · T004.
  - Aceptación · la generación se conserva al firmar y validar, con valor inicial para JWT heredados. Plan §3.

- [x] **T005b** Proteger el rehash y cubrir carreras de credenciales
  - Archivos · `internal/auth/usecase/login.go`, `internal/auth/usecase/rehash_test.go`, `internal/auth/usecase/fakes_test.go`.
  - Agente · `dev-go`. Dependencia · T004 y T005.
  - Aceptación · la actualización condicional preserva la nueva contraseña ante un rehash concurrente. Plan §3.

- [x] **T005c** Probar la comprobación de generación en las capas externas
  - Archivos · `internal/auth/adapter/mongo/user_repo_integration_test.go`, `internal/auth/adapter/http/revocation_test.go`.
  - Agente · `qa-go`. Dependencia · T005 y T005a.
  - Aceptación · pruebas verifican credenciales antiguas, nuevas y documentación del valor heredado. Plan §3.

- [x] **T006** Persistir y procesar solicitudes de correo
  - Archivos · `internal/auth/adapter/mongo/email_jobs.go`, `internal/auth/usecase/email_delivery.go`, `internal/auth/jobs/email_worker.go`, `internal/auth/jobs/email_worker_test.go`.
  - Agente · `dev-go`. Dependencia · T003.
  - Aceptación · ejecutar pruebas de trabajo con leases, reenvío, reintento acotado y descarte de cuentas inelegibles. Plan §3.

- [x] **T006a** Integrar puertos de desafíos y purga en baja
  - Archivos · `internal/auth/usecase/email_ports.go`, `internal/auth/usecase/deactivate.go`, `internal/auth/adapter/mongo/email_challenge_repo.go`.
  - Agente · `dev-go`. Dependencia · T006.
  - Aceptación · la baja limpia purga los desafíos en la misma transacción, incluso con SMTP desactivado. Plan §3.

- [x] **T007** Implementar los flujos de correo de cuenta
  - Archivos · `internal/auth/usecase/email.go`, `internal/auth/usecase/email_test.go`, `internal/auth/usecase/ports.go`.
  - Agente · `dev-go`. Dependencia · T005 y T006.
  - Aceptación · `go test ./internal/auth/usecase` cubre solicitudes uniformes, validación, uso único y restablecimiento. Plan §§2–3.

- [x] **T008** Construir el adaptador SMTP
  - Archivos · `internal/auth/adapter/smtp/sender.go`, `internal/auth/adapter/smtp/sender_test.go`.
  - Agente · `dev-go`. Dependencia · T007.
  - Aceptación · servidor de prueba verifica ambos modos TLS, fallas de certificado, plazos y supresión de datos sensibles. Plan §4.

- [x] **T009** Validar configuración por entorno
  - Archivos · `internal/config/email.go`, `internal/config/email_test.go`, `internal/config/config.go`.
  - Agente · `dev-go`. Dependencia · T008.
  - Aceptación · `go test ./internal/config` verifica omisión desactivada y valida los parámetros requeridos al activar. Plan §4.

- [x] **T010** Publicar ejemplos de entorno sin secretos
  - Archivos · `.env.example`, `deploy/.env.example`, `deploy/production/.env.example`.
  - Agente · `dev-go`. Dependencia · T009.
  - Aceptación · los tres ejemplos tienen valores ilustrativos y la función desactivada. Art. VI.

- [x] **T011** Exponer las rutas del contrato
  - Archivos · `internal/auth/adapter/http/email.go`, `internal/auth/adapter/http/routes.go`, `internal/auth/adapter/http/dto.go`, `internal/auth/adapter/http/account_limit.go`.
  - Agente · `dev-go`. Dependencia · T007 y T009.
  - Aceptación · rutas y cuerpo coinciden con OpenAPI, se aplican autenticación y límites, y el estado solo se expone en vistas privadas. Plan §2.

- [x] **T011a** Probar rutas de correo y perfil privado
  - Archivos · `internal/auth/adapter/http/email_test.go`, `cmd/api/routes_security_test.go`.
  - Agente · `dev-go`. Dependencia · T011.
  - Aceptación · cubrir errores del contrato, límites, respuesta genérica y separación entre vista privada y pública. Plan §2.

- [x] **T012** Conectar dependencias y ciclo de trabajo
  - Archivos · `cmd/api/main.go`, `internal/adapter/mongo/catalog/catalog.go`, `internal/adapter/mongo/validator.go`, `cmd/admin/enforce_validators_test.go`.
  - Agente · `dev-go`. Dependencia · T010 y T011.
  - Aceptación · arranque con SMTP desactivado y ciclo ordenado del trabajador cuando está activo. Mongo instrumenta índices y validación según catálogo. Plan §§3–4.

- [x] **T013** Acreditar flujos completos
  - Archivos · `internal/auth/adapter/http/email_integration_test.go`.
  - Agente · `qa-go`. Dependencia · T012.
  - Aceptación · con `go test -tags integration ./internal/auth/...` y validaciones de contrato se ejercen CA-01 a CA-07 con MongoDB, Redis y SMTP local. Plan §5.

- [x] **T013a** Verificar los índices en el catálogo
  - Archivos · `internal/adapter/mongo/catalog/catalog_test.go`, `internal/adapter/mongo/catalog/purpose_test.go`, `internal/adapter/mongo/catalog/catalog_integration_test.go`.
  - Agente · `qa-go`. Dependencia · T012.
  - Aceptación · el catálogo enumera 51 índices y MongoDB usa los índices nuevos de consulta.

- [x] **T013b** Verificar la inspección de índices desde administración
  - Archivos · `cmd/admin/ensurers_test.go`, `cmd/admin/indexes_integration_test.go`, `cmd/admin/indexes_command_integration_test.go`, `cmd/admin/testdata/indexes_baseline.json`.
  - Agente · `qa-go`. Dependencia · T013a.
  - Aceptación · el comando y las pruebas de índices reconocen las definiciones MongoDB efectivas.

- [x] **T013c** Verificar el ciclo de validadores desde administración
  - Archivos · `cmd/admin/enforce_validators_integration_test.go`.
  - Agente · `qa-go`. Dependencia · T012.
  - Aceptación · el validador de desafíos conserva su esquema en ambos modos y los campos de las demás colecciones mantienen su transición.

- [x] **T014** Revisar conformidad y operación
  - Archivos · `docs/servicios.md`, `memoria.md`, `ROADMAP.md`.
  - Agente · `revisor-constitucion`. Dependencia · T013.
  - Aceptación · registrar controles, compatibilidad, evidencias y pendientes de habilitación, con ruta de operación y custodia. Arts. VI, XI y XIII.

- [ ] **T015** Verificar despliegue de staging
  - Archivos · `memoria.md`.
  - Agente · `devops-mcp`. Dependencia · T014, CI y aprobación operativa.
  - Aceptación · validar despliegue, `/healthz`, `/readyz` y flujos HTTPS. Completar la entrega real con buzones aprobados antes de cerrar la tarea. Art. XIII.5.
