# Tareas 020 — Bitácora de auditoría inmutable y pruebas de seguridad avanzadas (backend)

- **Dueño propuesto:** BE-B (con BE-A para las rutas de cuenta y de pagos de la Fase 2) · **Estado:** aprobada el 2026-11-26 (Art. I) · `[P]` = paralelizable
- La **Fase 1** se implementa ya. La **Fase 2** está **BLOQUEADA** hasta que la spec 021 se fusione en `develop` (toca los mismos repositorios, esquemas, `user_repo.go` y `cmd/admin/main.go`). La **Fase 3** (C-10) depende de decisiones y acciones de personas.
- Cada tarea con código termina con `gofmt`, `go vet` y las pruebas en verde (y `golangci-lint` al cerrar la fase).

## Fase 1 — pruebas de seguridad

- [x] **T001** [P] Fuzzing nativo de Go: cursores, DTO, JWT, QR e IP del cliente
  - Archivos: `fuzz_test.go` en `internal/{bookings,items,notifications,chat,incidents,auth}/adapter/http`, `internal/platform/security`, `internal/handover/domain` e `internal/adapter/http/middleware`; `scripts/fuzz.sh`; corpus de regresión en `testdata/fuzz/`
  - Agente: `qa-go` · Dueño: BE-B · Depende de: —
  - Aceptación: RF-10, RF-11, RF-13, CA-07 (corpus) y CA-08 (regresión); 12 objetivos con semillas; cada uno pasa `go test -run=^$ -fuzz=<Objetivo> -fuzztime=20s`; los casos mínimos de un fallo quedan en `testdata/fuzz` y corren en `go test`
  - **Hecho (2026-11-26):** 12 objetivos; 20 s por objetivo en local. El fuzzing encontró un fallo real en `middleware.ClientIP` (dirección IPv6 con zona, p. ej. `::%[`): corregido quitando la zona y dejado como regresión (`testdata/fuzz/FuzzClientIP` y `TestClientIPIgnoresIPv6Zone`). Ver `docs/seguridad/pentest-interno.md` (H1).
  - Refs: RF-10 a RF-13

- [x] **T002** Fuzzing nocturno en CI
  - Archivos: `.github/workflows/fuzz-nightly.yml`
  - Agente: `dev-go` · Dueño: BE-B · Depende de: T001
  - Aceptación: RF-12; cron diario y `workflow_dispatch`; 12 objetivos × 2 min = 24 min (≥ 10 min); acciones fijadas por SHA; sin servicios de pago; un crash deja el trabajo en rojo y sube el caso como artefacto; antes de fuzzear corre el corpus como pruebas normales
  - **Hecho (2026-11-26):** el flujo cumple `policy.mjs`. Falta su primera ejecución en Actions (se valida al fusionar).
  - Refs: RF-12

- [x] **T003** Tabla de clasificación y pruebas de 401/403 por ruta, generadas desde el contrato
  - Archivos: `cmd/api/routes_security_test.go`
  - Agente: `qa-go` · Dueño: BE-B · Depende de: —
  - Aceptación: CA-09, CA-10; las 69 operaciones clasificadas (pública, sesión, dueño, administración) y coherentes con el contrato; 401 con el sobre estándar sin sesión y con 8 variantes de sesión inválida en las 62 operaciones protegidas; 403 de una sesión de usuario en las 6 de administración; `reject` y `cancel` con prueba propia de 401; el router es el real con dobles vacíos de casos de uso
  - **Hecho (2026-11-26):** 566 casos verdes; cada respuesta se valida además contra el contrato. Corre en cada PR sin Testcontainers.
  - Refs: RF-14, RF-15, RF-16

- [x] **T004** [P] Pruebas de IDOR en bookings, items, chat y notifications
  - Archivos: `idor_integration_test.go` en `internal/{bookings,items,chat,notifications}/adapter/http` (integración, MongoDB real)
  - Agente: `qa-go` · Dueño: BE-B · Depende de: —
  - Aceptación: RF-15, CA-10; una persona ajena (o con otro rol) no lee ni modifica el recurso de otra y este queda intacto; respuesta 403 o 404 según el contrato
  - **Hecho (2026-11-26):** 4 pruebas de integración. Las operaciones de dueño de entrega, devolución, pagos, calificaciones, incidencias y asistente quedan como pendientes manuales en `docs/seguridad/pentest-interno.md`.
  - Refs: RF-15

- [x] **T005** [P] Pruebas de las 3 rutas de Swagger UI por entorno
  - Archivos: `cmd/api/docs_routes_test.go`
  - Agente: `qa-go` · Dueño: BE-B · Depende de: —
  - Aceptación: RF-17, CA-11; `/docs`, `/docs/init.js` y `/docs/openapi.yaml` dan 200 en development y staging y 404 estándar en production; production se niega a arrancar con `DOCS_ENABLED=true`
  - **Hecho (2026-11-26):** usa `config.Load`, `docsHandler` y el router real; no requiere contenedores.
  - Refs: RF-17

- [x] **T006** ZAP activo autenticado con persona sintética
  - Archivos: `.github/workflows/zap-isolated.yml`
  - Agente: `dev-go` · Dueño: BE-B · Depende de: —
  - Aceptación: RF-18, CA-12; registro de una persona sintética en la API efímera, token enmascarado y entregado a ZAP como `Authorization`; la puerta sigue en `High` con excepciones con vencimiento; un paso comprueba que el escaneo alcanzó rutas protegidas; sin secretos reales ni salida a internet
  - **Hecho (2026-11-26) — sin validar en local:** necesita Docker con red interna y la imagen de ZAP; **hay que validarlo en la primera ejecución de Actions**. Se excluyen del escaneo `DELETE /me`, `POST /auth/logout` y `DELETE /me/push-tokens` (destruyen la sesión sintética); el rol admin queda como mejora.
  - Refs: RF-18

- [x] **T007** Checklist de pentest interno (OWASP WSTG / ASVS L2)
  - Archivos: `docs/seguridad/pentest-interno.md`
  - Agente: `spec-writer` · Dueño: BE-B · Depende de: T001, T003, T004, T005, T006
  - Aceptación: categorías WSTG y capítulos ASVS L2 mapeados a las 69 operaciones, con lo que cubre cada prueba automática, lo que queda manual, el registro de evidencias y los hallazgos; sin datos personales ni secretos
  - **Hecho (2026-11-26):** incluye el hallazgo H1 del fuzzing.
  - Refs: RF-14 a RF-18, RNF-06

- [x] **T016** [P] Pruebas de entrega, devolución y confirmación de pago: IDOR de tercero y concurrencia
  - Archivos: `internal/handover/adapter/http/{return_qr_test.go,third_party_integration_test.go}`, `internal/payments/adapter/http/{confirm_input_test.go,confirm_concurrent_integration_test.go}`
  - Agente: `qa-go` · Dueño: BE-B · Depende de: T004
  - Aceptación: un tercero recibe 404 (sin token) en `POST /bookings/{id}/delivery/qr`, `POST /bookings/{id}/return/qr` y `GET /bookings/{id}/return` con datos reales; `POST return/qr` con prueba unitaria propia; `GET return` con 200 en integración; `POST payments/{stage}/confirm` con etapa y cuerpo inválidos (unitaria y con datos reales) y confirmación concurrente en la que solo una gana
  - **Hecho (2026-11-28):** unitarias en verde con `-race`; las de integración compilan y las ejecuta el CI (Testcontainers no arranca en el equipo local).

## Fase 2 — bitácora inmutable (desbloqueada: la spec 021 ya está en `develop`)

> T008 (PR #156) y T009 (PR #161) ya estaban en `develop`; T010 a T012 se construyen encima en la rama `feat/SPEC-20-Fase-2` (2026-11-30).

- [x] **T008** Dominio y puerto de auditoría con cadena de hash
  - Archivos: `internal/audit/` (`entry.go`, `chain.go`, `recorder.go` y pruebas)
  - Agente: `dev-go` · Dueño: BE-B · Depende de: spec 021 fusionada
  - Aceptación: RF-02, RF-04, RNF-03, RNF-05; catálogo cerrado de acciones (RF-03); campos sin datos personales ni secretos; hash SHA-256 y génesis conocidos; cobertura ≥ 80 %
  - Verificado localmente: SHA-256 contrastado con un vector independiente, UTC en milisegundos, entradas inválidas rechazadas, 100 % de cobertura del paquete, `go vet`, lint del paquete y suite unitaria en verde. La persistencia y su activación corresponden a tareas posteriores.
  - Refs: RF-02 a RF-04

- [x] **T009** Repositorio MongoDB de `audit_log` (solo insertar) y permisos
  - Archivos: `internal/audit/adapter/mongo/` (repositorio, índices únicos en `seq` y `prevHash`, esquema), `docs/servicios.md` (rol de solo insertar y leer)
  - Agente: `modelador-mongo` · Dueño: BE-B · Depende de: T008
  - Aceptación: RF-01, CA-05, CA-06; inserción con reintento por clave duplicada, íntegra con dos réplicas a la vez; el usuario de la API no puede actualizar ni borrar (prueba de integración)
  - Refs: RF-01, RF-02

- [x] **T010** Instrumentar las acciones auditadas (fallo cerrado)
  - Archivos: casos de uso de administración, sanciones, incidencias, pagos y cuenta (con BE-A), sin cambiar el contrato
  - Agente: `dev-go` · Dueño: BE-B con BE-A · Depende de: T009
  - Aceptación: RF-03, RF-05, CA-01; cada acción del catálogo deja su registro; si no se puede escribir, la operación falla con 503 sin efectos; evento de seguridad al fallar; medición de latencia (≤ 10 ms orientativo)
  - Refs: RF-03, RF-05, RNF-04
  - **Hecho (2026-11-30):** `audit.Guard` (`internal/audit/guard.go`) une el puerto `Recorder` con `TxRunner`: la acción y su entrada van en UNA transacción y, si la entrada no se puede escribir, la operación responde 503 sin efectos y emite el evento `audit.write_failed`. Instrumentadas `sanction.apply`, `incident.close`, `admin.incident.note.add`, `admin.report.resolve`, `payment.report`, `payment.confirm` (misma transacción que el cambio), `account.delete` (dentro de la transacción de la baja), `admin.personal_data.read` (detalle de incidencia por un administrador) y, como eventos de seguridad críticos, `auth.admin_login` (fallo cerrado) y `auth.refresh_reuse` (mejor esfuerzo); estas dos se agregan al catálogo cerrado y al validador. Actor y objetivo son siempre ids de 24 hexadecimales. Sin cambios de contrato. Los avisos de `reports.Resolve` salen tras confirmar la transacción. Pendiente: `sanction.lift` (no existe la ruta) y los cambios de correo, contraseña y MFA (no pasan por esta Fase). Revisión de BE-A de las rutas de cuenta y pagos.

- [x] **T011** `cmd/admin audit-verify`
  - Archivos: `cmd/admin/` (subcomando y pruebas)
  - Agente: `dev-go` · Dueño: BE-B · Depende de: T009
  - Aceptación: RF-06, RF-08, CA-02 a CA-04; código 0 con cadena íntegra (total y hash de cabeza); código ≠ 0 con registro modificado, eliminado, insertado a mano o cadena cortada, indicando posición e identificador; `--export-head` y `--head` detectan un borrado de la cola
  - Refs: RF-06, RF-08
  - **Hecho (2026-11-30):** `cmd/admin audit-verify [--head HASH] [--export-head]` (`audit_verify.go`, verificador puro en `internal/audit/verify.go` que recalcula con `NewLink`, la misma función del escritor): solo lectura, salida 0/1/2, imprime solo `seq`, id y tipo de ruptura. Detecta modificado, eliminado, duplicado, reordenado, insertado a mano, cadena cortada, documento ilegible y cola borrada (con ancla). Añadido `cmd/admin audit-provision` (validador estricto e índices únicos con un usuario dbAdmin, antes de desplegar). Unitarias (cobertura de `internal/audit` 100 %) e integración con MongoDB real.

- [x] **T012** Retención y verificación periódica
  - Archivos: `docs/seguridad/` (política de 12 meses), flujo de CI de verificación contra una base de pruebas
  - Agente: `spec-writer` · Dueño: BE-B · Depende de: T011
  - Aceptación: RF-07; retención de 12 meses documentada; la CI ejecuta la verificación y falla si hay manipulación
  - Refs: RF-07
  - **Hecho (2026-11-30):** retención de 12 meses sin TTL en `docs/servicios.md` §11 y `docs/seguridad/respuesta-incidentes.md`. Verificación en la CI: `TestIntegrationVerifyDetectsTampering` y `TestIntegrationAuditVerifyCommand` (job de integración de `ci.yml`) fallan si la manipulación deja de detectarse. La verificación contra staging es manual y con ancla (no hay secretos de MongoDB en la CI).

- [x] **T018** [P] Pruebas de límite de tasa directas y cotas del contrato al día
  - Archivos: `internal/auth/adapter/http/email_ratelimit_test.go`, `internal/reco/adapter/http/read_ratelimit_test.go`, `cmd/api/routes_security_test.go`
  - Agente: `qa-go` · Dueño: BE-B · Depende de: T003
  - Aceptación: 429 con `Retry-After` y sobre estándar, por IP y por identidad, en `POST /auth/email-verification/request`, `/auth/email-verification/confirm` y `/auth/password-reset/confirm`; 429 en `GET /recommendations` y `DELETE /recommendations/history` (límite de lecturas compartido, por persona); las cotas de `TestEveryOperationIsClassified` (≥ 73 operaciones) y `TestProtectedOperationsRequireSession` (≥ 64 protegidas) coinciden con el contrato actual, de modo que una operación que desaparece falla
  - **Hecho (2026-11-28):** pruebas unitarias sin contenedores; verificadas en verde con `-race`.

- [x] **T019** Cerrar los huecos de cobertura directa de liveness, readiness y categorías
  - Archivos: `internal/adapter/http/readyz_integration_test.go`, `internal/adapter/http/router_test.go`, `cmd/api/routes_security_test.go`.
  - Agente: `qa-go` · Dueño: BE-B · Depende de: T003, T018 y pruebas de infraestructura de la spec 002.
  - Aceptación: `/healthz` devuelve 200 por HTTP antes y después de detener MongoDB en el entorno aislado de integración, con respuesta válida según OpenAPI. `/readyz` oculta la causa del fallo, conserva el identificador de petición y aplica las cabeceras de seguridad. `/api/v1/categories` rechaza la solicitud anónima y acepta una sesión de usuario válida sin permitir almacenar la respuesta autenticada en cachés compartidas.
  - Verificación: integrada en el [PR #160](https://github.com/VaivenEnterprise/VaivenApplication-Backend/pull/160). Pasaron la suite unitaria local, la integración con MongoDB 7 real y [CI obligatoria](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46369430405), junto con el [ZAP aislado](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46369430347).
  - Refs: 020 RF-14 · 002 RF-04 y RF-05 · 018 RF-01 · Art. VI, VII y IX.

## Fase 3 — cierre de C-10 (tareas humanas)

- [ ] **T013** Suplente de guardia con nombre y escalamiento
  - Archivos: `docs/seguridad/respuesta-incidentes.md`, variable `ALERT_ASSIGNEES`
  - Agente: persona (responsable) · Dueño: responsable · Depende de: **decisión humana: nombre y cuenta de GitHub del suplente** (`[NEEDS CLARIFICATION]`)
  - Aceptación: RF-20, CA-13; titular y suplente en `ALERT_ASSIGNEES`, recepción confirmada por el suplente y regla de escalamiento a los 15 min
  - Refs: RF-20

- [ ] **T014** Evidencias de entrega A3 a A6, simulacro y cadencia medida
  - Archivos: `docs/seguridad/respuesta-incidentes.md`, informe de C-10
  - Agente: persona (BE-B) · Dueño: BE-B · Depende de: T013
  - Aceptación: RF-19, RF-21, RF-22, CA-13 a CA-15; recepción confirmada de A3 a A6 (solo identificador, severidad, entorno y hora); acta del simulacro con fecha, escenario, tiempos y acciones, y la siguiente fecha trimestral; cadencia real de las últimas 20 ejecuciones (meta realista ≤ 6 h con el cron de GitHub; mejora futura documentada)
  - Refs: RF-19, RF-21, RF-22

- [x] **T017** [P] Pruebas de autorización con datos reales: notas de administración, estado de calificación e incidencias de un tercero
  - Archivos: `internal/incidents/adapter/http/trust_authz_integration_test.go` (integración, MongoDB real)
  - Agente: `qa-go` · Dueño: BE-B · Depende de: T004
  - Aceptación: `POST /admin/incidents/{id}/notes` da 401 sin sesión y 403 a un usuario sin rol de administración, y la incidencia queda sin notas; `GET /bookings/{id}/rating-status` y `POST /bookings/{id}/incidents` dan 404 a un tercero (y a un administrador que no es parte) sin crear incidencias
  - **Hecho (2026-11-28):** las pruebas compilan con `-tags=integration` y las ejecuta el CI (Testcontainers no arranca en el equipo local).

## Cierre

- [x] **T022** Evaluación QA y DevSecOps con decisión GO/NO-GO (2026-11-28)
  - Archivos: `docs/calidad/evaluacion-qa-devsecops-2026-11-28.md`
  - Agente: `qa-go` · Dueño: BE-B · Depende de: T016 a T018, T021
  - Aceptación: 34 preguntas con evidencia y estado; trazabilidad de 73 operaciones; rúbrica 10×10 sin puntos por controles planeados (línea base 63); matrices ASVS 5.0, Top 10:2025 y MASVS; pruebas locales registradas; SPEC-021 en copia aislada; plan de 4 dispositivos; plan priorizado con costo; decisión NO-GO justificada
  - Refs: RF de auditoría de la spec 020

- [ ] **T015** Despliegue
  - Archivos: ninguno de código nuevo; se verifica `deploy-staging` y la corrida de `fuzz-nightly.yml` y de `zap-isolated.yml` autenticado
  - Agente: `devops-mcp` · Dueño: BE-B · Depende de: Fase 1 fusionada (y, para la bitácora, las fases 2 y 3)
  - Aceptación: al fusionar en `develop`, `deploy-staging.yml` despliega staging; humo por HTTPS en verde; primera ejecución de Actions del fuzzing nocturno y del ZAP autenticado en verde (o con hallazgos registrados); CA-16 (sin diferencias en `openapi.yaml` ni `api/paths/`); `memoria.md` actualizada con la etiqueta `[BE-B]`
  - Refs: Art. XIII.5, RNF-01

- [x] **T021** [P] Matar mutantes de `internal/sanctions/domain` (corrida de mutación 45048990555)
  - Archivos: `internal/sanctions/domain/sanction_mutation_test.go`
  - Agente: `qa-go` · Dueño: BE-B · Depende de: ninguna
  - Aceptación: eficacia de mutación de `internal/sanctions/domain` ≥ 90 % (antes 73,7 %); sin cambios de código de producción
  - Refs: spec 017 T010

## Controles DevSecOps adicionales (T050 a T053)

- [ ] **T051** Verificar lecturas administrativas con ZAP en modo pasivo
  - Archivos: `.github/workflows/zap-isolated.yml`, `scripts/zap-admin-passive.sh`.
  - Agente: `qa-go` · Dueño: BE-B · Depende de: T006 y del comando `create-admin`.
  - Aceptación: ZAP observa dos lecturas de administración autenticadas (incidencias y reportes) en la red efímera sin salida. La comprobación falla si ambas rutas no devuelven 200 durante el escaneo, si cambia el alcance de solo lectura o si aparece un hallazgo alto fuera de excepción. Los artefactos públicos excluyen credenciales e informes crudos de la sesión administrativa.
  - Refs: RF-18 · `docs/seguridad/pentest-interno.md` §6.

- [x] **T050** [P] Semgrep OSS en CI con reglas propias
  - Archivos: `.semgrep/vaiven.yml`, `scripts/semgrep.sh`, `.github/workflows/ci.yml`, marcas `nosemgrep` justificadas en `internal/auth/adapter/http/handler.go`, `internal/ratings/adapter/http/handler.go`, `internal/reco/domain/synth/synth.go`
  - Agente: `qa-go` / devsecops · Dueño: BE-B · Depende de: ninguna
  - Aceptación: job «Semgrep» (imagen `semgrep/semgrep` 1.100.0 fijada por digest, sin telemetría) en la puerta «Required checks»; 4 reglas con severidad ERROR: (a) sin `mongo`/`bson` en `internal/*/domain` ni `internal/*/usecase`; (b) heurística de owner-check (handler que lee `{id}` sin usar `viewer(r)`/`userID(r)`/`auth.UserID`/`auth.Role`); (c) sin `math/rand`; (d) sin claves tipo password/token/secret en logs `slog`; cero hallazgos vigentes (excepciones: perfil público `GET /users/{id}`, calificaciones públicas y datos sintéticos de `reco/domain/synth`, cada una con `nosemgrep` comentado)
  - Refs: pentest interno §6, OWASP A01

- [x] **T054** [P] Regresiones de los pendientes manuales del pentest interno §6 (sin exploits ni escaneos)
  - Archivos: `internal/search/adapter/http/nosqli_regression_test.go`, `internal/search/adapter/mongo/nosqli_regression_test.go`, `internal/items/adapter/http/nosqli_regression_test.go`, `internal/bookings/adapter/http/nosqli_regression_test.go`, `internal/reports/domain/nosqli_regression_test.go`, `internal/adapter/http/xss_regression_test.go`, `internal/auth/adapter/http/mass_assignment_regression_test.go`, `internal/bookings/usecase/mass_assignment_regression_test.go`, `internal/bookings/adapter/http/mass_assignment_regression_test.go`, `internal/payments/adapter/http/mass_assignment_regression_test.go`
  - Agente: `qa-go` · Dueño: BE-B · Depende de: ninguna
  - Aceptación: NoSQLi: filtros de `GET /items` y listados con `$ne`, `$gt`, `{"$regex"}` y sintaxis de corchetes dan 400 en campos enumerados o se tratan como literal (cadena o regex escapada y anclada); XSS almacenado: texto con `<script>` sale como JSON inerte con `Content-Type: application/json`, `nosniff` y CSP `default-src 'none'`, con `<` escapado; enumeración: id inexistente o mal formado en `GET /users/{id}` responde igual, y la cuenta eliminada solo muestra id, nombre genérico y fecha; lógica de negocio: el cliente no fija `acceptedTotalCents` (solo lo confirma, otro valor es `quote_changed` sin crear reserva), precio, estado, dueño ni pagos; `PATCH /me` y el registro ignoran rol/estado; reportar/confirmar pago ignora montos y etapa del cuerpo. Sin hallazgos reales.
- [x] **T053** [P] ZAP con persona ADMIN (activo, 6 rutas) y baseline pasivo tras cada despliegue de staging
  - Archivos: `scripts/zap-admin-active.sh`, `.github/workflows/zap-isolated.yml`, `.github/workflows/zap-staging.yml`
  - Agente: `qa-go` / devsecops · Dueño: BE-B · Depende de: T006, T051
  - Aceptación: `zap-isolated.yml` ejecuta, además de la persona de usuario y de las 2 lecturas pasivas de T051, un escaneo activo con la persona admin sintética sobre las 6 operaciones `/admin/*` (red interna sin salida) y falla si no se alcanzan las 6 o si hay una High sin excepción; `zap-staging.yml` corre el baseline solo pasivo contra `vars.STAGING_URL` tras cada «Deploy staging» exitoso (`workflow_run`), con puerta en High y rechazo de producción
  - Refs: RF-18, pentest interno §6
- [x] **T052** [P] Escaneo de IaC Bicep con PSRule for Azure (puerta de seguridad)
  - Archivos: `ps-rule.yaml`, `scripts/psrule-iac.ps1`, `.github/workflows/iac.yml`, `docs/seguridad/iac-riesgos-aceptados.md`
  - Agente: `qa-go` / devsecops · Dueño: BE-B · Depende de: ninguna
  - Aceptación: paso «PSRule for Azure» (módulo 1.47.0 fijado, gratuito) en `iac.yml`; falla con reglas de nivel Error del pilar Security; riesgos aceptados (subred sin NAT, salida lateral del NSG, Trusted Launch en ARM, SSH por IP de administración) suprimidos con motivo y fecha de revisión; prueba negativa local sin supresiones falla con 2 reglas
  - Refs: pentest interno §6
