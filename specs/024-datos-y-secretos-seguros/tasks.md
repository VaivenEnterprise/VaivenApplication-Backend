# Tareas 024 — Datos y secretos seguros

**Estado** · Propuesta: nada se aplica en Azure sin aprobación. Ejecutar una tarea a la vez y validar con `make fmt lint test` o su equivalente. Rama de fase: `feat/SPEC-24-Fase-N`.

## Fase 1 — TLS interno (cierra H4)

- [x] **T001** Configuración y política de TLS hacia las bases
  - Archivos · `internal/config/config.go`, `internal/config/redis.go`, `internal/config/datatls.go`, `internal/config/datatls_test.go`.
  - Agente · `dev-go`. Dependencia · aprobación de la spec.
  - Aceptación · CA-03: staging y production rechazan un host no local sin TLS sin repetir la URI; `DATA_TLS_ALLOW_PLAINTEXT` lo permite; development no cambia. Plan §1.

- [x] **T002** Clientes de MongoDB y Redis con CA privada
  - Archivos · `internal/platform/mongodb/client.go`, `internal/platform/redis/client.go`, `internal/platform/mongodb/tls_test.go`, `internal/platform/redis/tls_test.go`, `internal/platform/tlstest/tlstest.go`.
  - Agente · `dev-go`, `modelador-mongo`. Dependencia · T001.
  - Aceptación · RF-01 y RF-02: solo se confía en la CA dada, TLS 1.2+, sin cambio si no se pasa la opción; `go test -race ./internal/platform/...` verde.

- [x] **T003** Conectar la configuración en la API y en `cmd/admin`
  - Archivos · `cmd/api/main.go`, `cmd/admin/*.go` (una línea por conexión), `go.mod` (`testcontainers-go` pasa a directa).
  - Agente · `dev-go`. Dependencia · T002.
  - Aceptación · `go build ./...` y `go vet` limpios; la API anuncia `DATA_TLS_ALLOW_PLAINTEXT` si está activo.

- [x] **T004** Integración con TLS real
  - Archivos · `internal/platform/mongodb/tls_integration_test.go`, `internal/platform/redis/tls_integration_test.go`.
  - Agente · `qa-go`. Dependencia · T002.
  - Aceptación · CA-01 y CA-02 con testcontainers: con la CA correcta funciona; en claro, con otra CA, con un nombre fuera del SAN, sin usuario o como `default` falla; ACL con límite, caché, Lua y revocación; `NOPERM` fuera del prefijo.

- [x] **T005** Script de la CA y los certificados
  - Archivos · `deploy/ha/tls-init.sh`.
  - Agente · `dev-go` (sin código de Go) con `devops-mcp` para revisar. Dependencia · —.
  - Aceptación · CA-05: idempotente; la clave de la CA queda 0400 root; SAN completo; `status`, `check`, `renew`, `acl`, `prep`, `env` y `revert-env` sin imprimir valores. Probado en contenedor Ubuntu.

- [x] **T006** Compose con TLS y ACL
  - Archivos · `deploy/base/docker-compose.yml`, `deploy/production/docker-compose.yml`, `deploy/docker-compose.yml`.
  - Agente · `modelador-mongo`. Dependencia · T005.
  - Aceptación · RF-04 y RF-05: `requireTLS`, `port 0` + `tls-port`, ACL sin `default`, healthchecks con TLS, CA montada en la API. Probado con las mismas banderas: replica set autoconectado por TLS, Redis responde solo por TLS.

- [x] **T007** Aprovisionamiento, respaldos y envío a VM2
  - Archivos · `deploy/ha/provision-staging-data.sh`, `deploy/production/provision-data.sh`, `deploy/ha/vm1-push.sh`, `deploy/ha/vm2-receive.sh`, `deploy/remote-deploy.sh`, `scripts/backup.sh`, `scripts/restore.sh`.
  - Agente · `dev-go`. Dependencia · T005, T006.
  - Aceptación · RF-07 y RF-08: `vm1-push.sh ca` envía solo el certificado público; `vm2-receive.sh ca` rechaza claves; `remote-deploy.sh` exige la CA si el `.env` la pide; el respaldo y la restauración usan TLS cuando el contenedor monta la CA.

- [x] **T008** Runbook y documentos
  - Archivos · `docs/seguridad/tls-interno-runbook.md`, `docs/migracion-cuenta-nueva.md` (nota), `ROADMAP.md`, `memoria.md`.
  - Agente · `spec-writer`. Dependencia · T005–T007.
  - Aceptación · orden exacto de aplicación en staging con ventana, comprobaciones y reversión; renovación.

- [ ] **T009** Aplicar en staging (ventana)
  - Archivos · ninguno (operación). Agente · `devops-mcp`, con aprobación por llamada (Art. XIII.4).
  - Dependencia · PR de la fase 1 fusionada en `develop` y aprobación humana de la ventana.
  - Aceptación · CA-04 con la evidencia del runbook §7: rechazo en claro desde VM2, TLS correcto en 27017 y 6379, `/readyz` listo en las dos VMs, sin errores de TLS en los registros.

- [ ] **T010** Despliegue (Art. XIII.5)
  - Agente · `devops-mcp`. Dependencia · T009.
  - Aceptación · `deploy-staging.yml` verde con la imagen nueva; verificación por HTTPS en ambas VMs; `DATA_TLS_ALLOW_PLAINTEXT` ausente de los `.env`; evidencia en `memoria.md`.

## Fase 2 — Key Vault (cierra la mitad de H5)

- [x] **T011** Bicep: Key Vault, identidad de las VMs y roles
  - Archivos · `infra/modules/ha-keyvault.bicep`, `infra/modules/ha-network.bicep`, `infra/modules/pilot-vm.bicep`, `infra/ha.bicep`, `infra/params/ha.bicepparam`.
  - Agente · `devops-mcp` (solo código; sin llamar a Azure). Dependencia · aprobación de la fase.
  - Aceptación · CA-06: `bicep build` y lint sin errores; RBAC, borrado suave de 90 días, protección contra purga, `defaultAction: Deny`, regla de subred y de IP de administración; `Secrets User` solo sobre el vault.

- [x] **T012** Verificador del IaC ampliado
  - Archivos · `scripts/verify-ha-iac.mjs`, `.github/workflows/iac.yml` (si cambia la lista de rutas).
  - Agente · `qa-go`. Dependencia · T011.
  - Aceptación · el verificador conoce el módulo nuevo y falla con contrapruebas (vault abierto, sin purga, rol más amplio, sin identidad).

- [x] **T013** Biblioteca y `kv-fetch.sh`
  - Archivos · `deploy/kv-lib.sh`, `deploy/kv-fetch.sh`, `tests/kv/`.
  - Agente · `dev-go`. Dependencia · —.
  - Aceptación · RF-12 y CA-08: IMDS → token → REST con un servidor simulado; archivo 600 y atómico; falla sin tocar el anterior; el token y los valores no aparecen en `argv` ni en la salida.

- [x] **T014** `kv-import.sh` y `kv-verify.sh`
  - Archivos · `deploy/kv-import.sh`, `deploy/kv-verify.sh`, `tests/kv/`.
  - Agente · `dev-go`. Dependencia · T013.
  - Aceptación · RF-14 y CA-09 contra el servidor simulado: importa sin imprimir, es idempotente, `verify` detecta una diferencia y un permiso incorrecto.

- [x] **T015** `remote-deploy.sh`, Compose y workflow
  - Archivos · `deploy/remote-deploy.sh`, `deploy/docker-compose.yml`, `.github/workflows/deploy-staging.yml`, `.github/workflows/deploy-production.yml`, `.github/scripts/vm-run.sh` (producción solo cambia con `vars.SECRETS_SOURCE_PRODUCTION`), `.github/workflows/ci.yml` (pruebas `tests/kv`).
  - Agente · `dev-go`. Dependencia · T013.
  - Aceptación · RF-13 y CA-07: `SECRETS_SOURCE=keyvault` usa tmpfs; sin definir, nada cambia; verificado con pruebas estáticas del script y del Compose (`tests/kv`); el flujo completo se comprueba en la ventana de staging (runbook §5).

- [x] **T016** Runbook de Key Vault y documentos
  - Archivos · `docs/seguridad/key-vault-runbook.md`, `docs/migracion-cuenta-nueva.md` (nota), `memoria.md`.
  - Agente · `spec-writer`. Dependencia · T011–T015.
  - Aceptación · orden exacto de aplicación en staging, ventana de importación, verificación, reversión y retiro de `.env`.

- [ ] **T017** Aplicar en staging
  - Agente · `devops-mcp`, con aprobación por llamada. Dependencia · PR de la fase 2 fusionada, aprobación humana y decisiones de la spec §6.
  - Aceptación · Key Vault creado y verificado; importación y `kv-verify.sh` al 100 %; un despliegue con `SECRETS_SOURCE=keyvault` en ambas VMs; rol de importación retirado.

- [ ] **T018** Despliegue (Art. XIII.5)
  - Agente · `devops-mcp`. Dependencia · T017.
  - Aceptación · `deploy-staging.yml` con `SECRETS_SOURCE=keyvault` verde; `/readyz` listo; evidencia en `memoria.md`.

## Fase 3 — Observabilidad de costo cero (PR aparte, solo Bicep y la capa de logs)

- [x] **T019** Módulo de observabilidad y Defender gratuito
  - Archivos · `infra/modules/ha-observability.bicep`, `infra/security-free.bicep`, `infra/ha.bicep`, `infra/params/ha.bicepparam`.
  - Agente · `devops-mcp` (solo código; sin llamar a Azure). Dependencia · aprobación de la fase.
  - Aceptación · RF-15, RF-16, RF-18, RF-19: compila, lint limpio; tope diario, agente, 4 alertas, plan gratuito.

- [x] **T020** Verificadores y CI
  - Archivos · `scripts/verify-ha-iac.mjs`, `scripts/verify-security-free.mjs`, `.github/workflows/iac.yml`.
  - Agente · `qa-go`. Dependencia · T019.
  - Aceptación · CA-10 y CA-11 con contrapruebas.

- [x] **T021** Logs JSON de la API hacia el syslog
  - Archivos · `internal/platform/logger/logger.go` y su prueba, `deploy/ha/logging-syslog.yml`, `deploy/remote-deploy.sh`.
  - Agente · `dev-go`. Dependencia · —.
  - Aceptación · RF-17: staging escribe JSON; la capa de logs solo se suma si existe el archivo; sin ella nada cambia.

- [x] **T022** Runbook de observabilidad y documentos
  - Archivos · `docs/seguridad/observabilidad-runbook.md`, `memoria.md`, `ROADMAP.md`.
  - Agente · `spec-writer`. Dependencia · T019–T021.

- [ ] **T023** Aplicar en staging (what-if, creación, capa de logs, alerta de prueba)
  - Agente · `devops-mcp`, con aprobación por llamada. Dependencia · PR fusionado y aprobación humana.
  - Aceptación · CA-12 y el costo del primer mes leído en Cost Management.

## Cifrado por campo (adenda a la fase 2)

- [x] **T031** Cifrar `users.phone` en reposo con AES-256-GCM (costo cero)
  - Archivos · `internal/platform/security/piicrypto.go`, `internal/config/auth.go`, `internal/auth/adapter/mongo/{pii_phone.go,user_repo.go}`, `cmd/admin/{encrypt_pii.go,main.go}`, `cmd/api/main.go`, `.env.example`, `docs/seguridad/cifrado-por-campo.md`.
  - Agente · `dev-go` + `modelador-mongo` + `qa-go`. Dependencia · spec 021 (sin `null`), spec 019 (patrón del cifrador).
  - Aceptación · el documento de MongoDB no contiene el teléfono en claro; `/me` y `/users/{id}` devuelven lo mismo; `PII_ENCRYPTION_KEY` propia con rotación; AAD por cuenta y campo; lectura tolerante del texto en claro heredado; `admin encrypt-pii` con dry-run por omisión, `--apply --backup-ref`, idempotente y solo conteos; la baja sigue haciendo `$unset`. Despliegue por pasos en `docs/seguridad/cifrado-por-campo.md` (pendiente de ejecutar en staging por `devops-mcp`).

## Fase 4 (fuera de esta spec)
## Fase 4 (JWT ES256; F4-02 sigue fuera de esta spec)

- [x] **F4-01** JWT ES256 con `kid`, rotación sin corte y clave en Key Vault. **Código y pruebas hechos** (`security.NewJWTWithKeys`, `JWT_SIGNING_KEY/KID`, `JWT_VERIFY_KEYS`, `JWT_ACCEPT_HS256`, `admin jwt-keygen`; runbook en `docs/seguridad/rotacion-jwt-es256.md`). Falta solo el despliegue: generar la clave en VM1, `kv-import.sh` y las dos fases del runbook §5 (`devops-mcp`, con aprobación humana); no cierra H5 hasta entonces.
- [ ] **F4-02** Retiro del `.env` de staging y producción y adaptación de `vm-admin.sh`, `set-ai-key.sh` y `set-reco.sh` para leer `/run/vaiven/<entorno>.env`.
