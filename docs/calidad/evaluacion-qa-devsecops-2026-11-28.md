# Evaluación QA y DevSecOps — VAIVÉN backend (2026-11-28)

Responsable: QA/DevSecOps (sesión asistida). Documento de evidencia de la spec 020 (auditoría de pruebas). **Decisión: NO-GO en staging y en producción** (sección 10).

## 0. Alcance y estado fijado

| Elemento | Valor | Evidencia |
|---|---|---|
| Fecha y hora de corte | 2026-11-28 22:46 UTC | `date -u` |
| Backend `develop` (SHA evaluado) | `90625000cecc696415a152e12b1bcec2cec9d7af` (merge PR #137) | `git rev-parse origin/develop` |
| Backend `main` | `4da500fc8257c452d952ea6c97b24d9bf41821b1` (merge PR #135) | `git rev-parse origin/main` |
| App móvil (SHA/build) | **No disponible** (repositorio aparte) | — |
| Staging (cuenta nueva) | `https://vaiven-api.westus2.cloudapp.azure.com:8443` → `version=9062500` | `GET /api/v1/meta` en vivo |
| Producción (cuenta nueva) | **Sin desplegar** (`:443` no responde) | `curl` en vivo |
| Producción (cuenta vieja) | `vaiven-staging…:443` → `version=32f9e52` | `GET /api/v1/meta` en vivo |
| Staging (cuenta vieja) | `vaiven-staging…:8443` → `version=d8888f9` | `GET /api/v1/meta` en vivo |

Estados usados en este documento, cada uno con su propia evidencia:

- **Fusionado**: commit alcanzable desde `develop`/`main` (`git merge-base`).
- **CI verde**: corrida de GitHub Actions con su URL.
- **Desplegado**: versión que devuelve `/api/v1/meta` en vivo.
- **Verificado en vivo**: comando de solo lectura contra el entorno (`curl`, `admin verify-no-nulls`).
- **Local**: corrida en la máquina de QA con datos sintéticos (logs en el scratchpad de la sesión).
- **Pendiente**: sin evidencia; no suma puntos.

Corridas de GitHub del SHA exacto `9062500`: CI push [46194749128](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46194749128), CI PR [46194847212](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46194847212), IaC [46194847238](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46194847238), Smoke [46194749136](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46194749136) y Deploy staging [46195704750](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46195704750), todas en verde. No hay corrida de ZAP isolated para ese SHA; la última es [46188852611](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46188852611) sobre `aa6c2c3`.

## 1. Las 34 preguntas de la evaluación

| # | Pregunta | Respuesta | Evidencia | Estado | Brecha |
|---|---|---|---|---|---|
| 1 | Nube | Microsoft Azure (westus2) | `infra/ha.bicep`, `rg-vaiven-ha` | Verificado en vivo | — |
| 2 | ¿Se despliega en la nube? | Sí. Staging en 2 VMs; producción en la cuenta nueva aún no | `/api/v1/meta` en vivo; Deploy staging 46195704750 | Staging: desplegado. Producción nueva: pendiente | Desplegar producción (requiere aprobación) |
| 3 | Servicios externos | Cloudinary (imágenes y CDN), Groq (IA, compatible con OpenAI), SMTP (apagado), Expo Push, GHCR, GitHub Actions, Let's Encrypt, Better Stack (sin aplicar) | `.env.example`, `internal/images/adapter/cloudinary`, `internal/ai/adapter/openai`, `internal/notifications/adapter/expo` | Código | Inventario de datos por proveedor (LFPDPPP) |
| 4 | % de seguridad DevSecOps | **61/100** con la rúbrica estricta; línea base histórica 63/100 | Sección 3 | Recalculado | Faltan ≥30 puntos para ≥91 |
| 5 | Controles (SAST, DAST, secretos, validación) y faltantes OWASP | Ver sección 3 | `.github/workflows/*`, `docs/seguridad/*` | Código + CI | MFA, vault, TLS interno, HSTS en producción, firma en producción |
| 6 | ¿Nivel bancario/fintech? | No. Nivel sólido de startup | Sección 3 | Evaluado | MFA, KMS/HSM, mTLS, WAF, SIEM, bitácora WORM, pentest externo |
| 7 | Vulnerabilidades críticas/altas | 6 altas abiertas, 0 críticas explotables sin credenciales | Sección 3.5 | Evaluado | Sección 9 |
| 8 | Herramientas DevSecOps en CI | CodeQL (puerta ≥7), golangci-lint con gosec, govulncheck, gitleaks, scan-archives, Trivy (CRITICAL/HIGH), SBOM CycloneDX, ZAP activo y autenticado, fuzz nocturno, mutación con gremlins, Dependabot, `policy.mjs`, verificadores Bicep, Trivy sobre Terraform | `ci.yml`, `zap-isolated.yml`, `fuzz-nightly.yml`, `mutation.yml`, `iac.yml` | CI verde (salvo mutación, ver §4) | Semgrep propio, escaneo de Bicep |
| 9 | Herramientas DevSecOps en CD | Staging: digest, Trivy, SBOM, cosign sign/attest/verify con 2 pruebas negativas, OIDC con rol mínimo, smoke HTTPS y rollback. Producción: script manual sin `cosign verify` | `deploy-staging.yml`, `scripts/deploy-production.sh` | CI verde (staging) | Firma verificada en producción |
| 10 | Endpoints / sin spec | **73** operaciones (64 protegidas, 9 públicas); **0 sin spec** | Sección 2; `TestEveryOperationIsClassified` | Código | — |
| 11 | Agentes de IA | 11: 4 nativos de OpenCode (plan, build, explore, general) y 7 propios (spec-writer, dev-go, modelador-mongo, qa-go, gestor-repo, devops-mcp, revisor-constitucion). En la app: sugerencias y asistente | `AGENTS.md` §4, `.opencode/agents/` | Código | — |
| 12 | Skills | 5: sdd-workflow, go-clean-architecture, mongodb-go-patterns, api-rest-conventions, mcp-deploy | `.opencode/skills/` | Código | — |
| 13 | ¿Memoria.md? | Sí, `memoria.md` (379 líneas, desde 2026-10-26) | `memoria.md` | Código | La cabecera dice 2026-10-28 pero hay entradas posteriores |
| 14 | Pruebas unitarias | **968** funciones (sin TestMain, fuzz ni benchmarks); 103 paquetes OK, 0 FAIL, `-race`, cobertura 75,6 % | Local: `go test -race -cover ./...`; CI 46194749128 | Local + CI verde | 4 paquetes `adapter/mongo` solo se prueban con integración |
| 15 | Pruebas de seguridad | ~140 funciones Go (27 de integración) + 576 subtests 401 + 49 Node + 23 Python + ZAP + fuzz (12) + mutación; todas verdes salvo mutación | `cmd/api/routes_security_test.go`, `tests/security-*.test.mjs`, `scripts/*_test.py` | Local + CI | Mutación de `sanctions/domain` bajo el umbral (§4) |
| 16 | Pruebas de integración | **195** (196 con la de rendimiento); `-race` local: 107 paquetes OK (2 fallos ambientales que pasaron al repetir) | Local `int.log`; CI Quality | Local + CI verde | — |
| 17 | Endpoints sin algún tipo de prueba | Antes: 1 sin unitaria directa, 2 sin integración directa, 5 sin seguridad directa, 3 sin IDOR. Tras los PR #138–#140: ver sección 2 | Sección 2 | PR abiertos (CI verde) | Dispositivo: 58/73 sin prueba contra entorno real |
| 18 | Otras pruebas | Smoke diario, carga k6 (estrés y soak), mutación, contrato OpenAPI, fuzz (12), benchmarks (4), e2e de chat, ZAP, verificadores IaC, laboratorios lab018 | `scripts/`, `tests/`, workflows | CI / scripts | ZAP baseline (`zap.yml`) sin corridas |
| 19 | Instancias del backend | 2 VMs (`vaiven1-vm` datos + API, `vaiven2-vm` API): 2 réplicas de la API por entorno | `infra/ha.bicep`; `az vm list` | Verificado en vivo | Datos en un solo nodo |
| 20 | Dónde hay caché | Respuestas del asistente de IA (TTL 1 h) por el puerto `cache.Cache` | `internal/assistant/usecase/assistant.go` | Código | — |
| 21 | ¿Redis? | Sí, Redis 7: caché, límite de tasa y revocación de tokens | `internal/platform/redis` | Verificado en vivo (`/readyz` redis ok) | Sin TLS ni ACL |
| 22 | ¿Logout? | Sí, `POST /api/v1/auth/logout` (revoca familia de refresh en Mongo y access en Redis) | `internal/auth/usecase/logout.go`; fi:240 | CI | — |
| 23 | MCP | `azure`, `cloudinary-assets`, `cloudinary-config`, `github` | `opencode.json` | Código | — |
| 24 | Bases de datos | MongoDB 7 (NoSQL documental, replica set con keyFile) y Redis 7 (clave-valor) | `deploy/*/docker-compose.yml` | Verificado en vivo | — |
| 25 | Optimización de BD | 51 índices (9 únicos, 9 TTL, 4 parciales, 1 2dsphere, 1 texto, 27 compuestos), `$jsonSchema`, transacciones snapshot/majority, paginación por cursor, driver sin null | `internal/adapter/mongo/indexes.go`; `admin indexes` (51 OK en la copia) | Local | Pool y `readPreference` sin ajustar; validadores en modo tolerante |
| 26 | ¿Load Balancer? | Sí, Azure Load Balancer Standard público (L4), sondeo HTTPS `/healthz` | `infra/modules/ha-load-balancer.bicep` | Verificado en vivo | — |
| 27 | IaC | Bicep (Azure) y Terraform (Better Stack, sin aplicar) | `infra/` | CI verde (IaC validation) | Escáner de Bicep |
| 28 | SSL/TLS | Sí. Let's Encrypt, TLS ≥1.2, HTTPS forzoso. HSTS de 1 día solo en staging | `curl -I` en vivo | Verificado en vivo | HSTS en producción |
| 29 | Arquitectura | Monolito modular con API REST (16 módulos, Clean Architecture) | `cmd/api/modules.go`, `internal/architecture_test.go` | Código | — |
| 30 | CDN de imágenes | Sí, Cloudinary (URLs firmadas con caducidad, invalidación al borrar) | `internal/images/adapter/cloudinary` | Código | — |
| 31 | Observabilidad en la nube | Parcial: logs JSON en la VM, health/ready, alertas A1–A6 por Actions | `scripts/alert-scan.sh`, `security-alerts.yml` | CI verde (46192750578) | Sin Azure Monitor/Log Analytics, sin métricas ni trazas, Better Stack sin aplicar |
| 32 | ¿JWT con Redis? | Sí, para la revocación de access tokens; los refresh viven en Mongo como hash | `internal/platform/redis/revocation.go` | CI | — |
| 33 | Caching / Rate limiting / Middleware / Pagination / Indexing / JSON / Compression | Sí / Sí / Sí (9 en cadena) / Sí (cursor) / Sí (51) / Sí / gzip implementado pero apagado | `internal/adapter/http/router.go`, `middleware/compress.go` | Código | Compresión desactivada |
| 34 | Versionamiento | `/api/v1`, versión en `/meta`, imagen etiquetada por commit | `handler/meta.go`, `deploy-staging.yml` | Verificado en vivo | Sin tags git, semver ni CHANGELOG |

## 2. Trazabilidad de las 73 operaciones

Datos iniciales contrastados contra `9062500`: **73 operaciones, 64 protegidas, 51 índices, 968 unitarias: confirmados.** La cifra de integración se corrige a **195** (la cifra «196» sumaba 1 prueba `integration && perf`; «218» contaba además 22 `TestMain`).

Cobertura antes de esta evaluación (D = directa: la prueba llama a esa ruta; I = indirecta: solo el iterador genérico `TestProtectedOperationsRequireSession`, que envía 9 variantes de token inválido a las 64 protegidas, 576 subtests):

| Tipo | Directa | Solo indirecta o sin prueba |
|---|---|---|
| Unitaria | 72/73 | `POST /bookings/{id}/return/qr` |
| Integración | 71/73 | `GET /healthz` (sin prueba), `GET /bookings/{id}/return` (solo 401) |
| Seguridad (401/403/IDOR/429/validación) | 68/73 | `GET /categories`, `DELETE /recommendations/history`, `/healthz`, `/readyz`, `/meta` |
| IDOR de tercero en rutas de dueño (27) | 18 integración + 4 por rol + 2 con doble | **3 sin prueba**: `delivery/qr`, `return/qr`, `GET return` |
| 403 admin (6) | 6/6 unitaria, 5/6 integración | `POST /admin/incidents/{id}/notes` sin integración |
| Dispositivo / entorno real | 15/73 (`chat-e2e.ps1`: 12, `smoke.sh`: 3) | 58/73 |

Regresiones añadidas en esta evaluación (solo `*_test.go`, sin cambios de código de producción; ninguna reveló un fallo):

| PR | Tarea | Cubre | CI |
|---|---|---|---|
| [#138](https://github.com/VaivenEnterprise/VaivenApplication-Backend/pull/138) | 020-T016 | Unit `TestIssueQRReturn`; validación de `payments/{stage}/confirm`; integración: tercero → 404 en `delivery/qr`, `return/qr`, `GET return`, 200 de `GET return` para las partes; 10 confirmaciones concurrentes → solo una gana | [46199259319](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46199259319) verde |
| [#139](https://github.com/VaivenEnterprise/VaivenApplication-Backend/pull/139) | 020-T017 | 401/403 en `POST /admin/incidents/{id}/notes` (integración); tercero y admin ajeno → 404 en `rating-status` y `POST /bookings/{id}/incidents` | [46199357410](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46199357410) verde |
| [#140](https://github.com/VaivenEnterprise/VaivenApplication-Backend/pull/140) | 020-T018 | 429 directos en las 4 rutas de correo (por IP y por identidad) y en lecturas de recomendaciones; cotas exactas 73/64 en `routes_security_test.go` | [46199821361](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46199821361) verde |
| [#141](https://github.com/VaivenEnterprise/VaivenApplication-Backend/pull/141) | 020-T021 | Mutantes de `internal/sanctions/domain`: eficacia 73,68 % → 100 % (vivos 5 → 0); 5 sin cubrir son expresiones `case` que Go no instrumenta | Mutation [46200918467](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46200918467) verde; Quality en cola al corte |

Con #138–#140 fusionados: unitaria directa 73/73, integración directa 72/73 (`/healthz` queda con prueba unitaria y smoke en vivo), IDOR de tercero 27/27. La matriz completa con citas archivo:línea por operación está en el anexo A.

## 3. Seguridad

### 3.1 Rúbrica (10 dominios × 10)

Regla: no hay puntos por controles planeados, en borrador o por pruebas sin resultado registrado. Línea base histórica: **63/100**.

| Dominio | Puntos | Lo que cuenta | Lo que no cuenta todavía |
|---|---|---|---|
| SAST | 8 | CodeQL con puerta, golangci-lint + gosec (0 avisos local), govulncheck (limpio), fuzz | Semgrep propio; mutación con fallo abierto |
| DAST | 6 | ZAP activo y autenticado (aislado), 576 casos 401, IDOR automático | ZAP sin corrida en el SHA evaluado; sin rol admin; sin pentest externo |
| SCA | 8 | govulncheck, Trivy por digest (bloqueó un caso real), Dependabot, SBOM | Producción sin escaneo propio |
| Secretos | 6 | gitleaks (273 commits, 0 fugas), scan-archives, rotación P-1/P-2 | Historial con `.env` (P-3), sin Key Vault, push protection sin evidencia |
| IaC | 6 | Bicep lint, verificadores con mutaciones, what-if limpio, NSG estricto | Sin Checkov/PSRule, sin Trusted Launch, sin diagnósticos |
| Cadena de suministro | 6 | Acciones por SHA, imágenes por digest, cosign en staging | Producción sin `cosign verify`, sin SLSA |
| AuthN/Z | 6 | argon2id, JWT con iss/aud/jti/sid, refresh rotativo, revocación en Redis | Sin MFA, sin step-up, HS256 sin `kid` |
| Validación | 7 | validator, 1 MiB, contrato 73/73, fuzz, `$jsonSchema` | NoSQLi/XSS/lógica de negocio sin prueba |
| Monitoreo y respuesta | 4 | Eventos C-02, evaluador A1–A6 con pruebas | Recepción de alertas sin acreditar (C-10), sin `audit_log`, sin logs centralizados |
| Infra/red | 4 | TLS ≥1.2, NSG, Mongo/Redis sin puertos públicos, LB con sondeo | HSTS en producción, TLS interno, WAF, Trusted Launch, un solo nodo de datos |
| **Total** | **61/100** | | |

### 3.2 OWASP ASVS 5.0 (L2)

| Capítulo | Evidencia | Responsable | Aplica | Resultado |
|---|---|---|---|---|
| V1 Encoding y sanitización | Filtros tipados, fuzz, CSP `default-src 'none'` | dev-go, qa-go / BE-B | Sí | Parcial (NoSQLi/XSS sin prueba) |
| V2 Validación y lógica de negocio | 1 MiB, contrato, POL-01..17 | dev-go, qa-go / BE-A, BE-B | Sí | Parcial |
| V3 Frontend web | Solo `/docs` (CSP, SRI, 404 en producción) | dev-go | N/A (sin frontend web) | Cumple |
| V4 API y servicios web | OpenAPI 73, 576 casos 401, CORS por lista, 429 | dev-go, qa-go | Sí | Parcial |
| V5 Archivos | Solo firma de subida a Cloudinary | dev-go, devops-mcp / BE-B | Sí (acotado) | Sin evidencia |
| V6 Autenticación | argon2id, límites por cuenta e IP | dev-go / BE-A | Sí | No cumple (sin MFA) |
| V7 Sesiones | Rotación, revocación ≤60 s | dev-go, qa-go / BE-A | Sí | Parcial (sin step-up ni dispositivos) |
| V8 Autorización | Roles, owner-checks, IDOR 27/27 con PR #138–#139 | dev-go, qa-go / BE-A | Sí | Parcial |
| V9 Tokens autocontenidos | alg fijo, iss/aud, `alg:none` rechazado | dev-go / BE-A | Sí | Parcial (HS256 sin `kid`) |
| V10 OAuth/OIDC | El backend no es cliente ni servidor OAuth | — | N/A | N/A |
| V11 Criptografía | argon2id, `crypto/rand`, SHA-256 | dev-go, devops-mcp / BE-B | Sí | Parcial (llaves en `.env`) |
| V12 Comunicación segura | TLS ≥1.2 externo | devops-mcp / BE-B | Sí | Parcial (sin TLS interno ni HSTS en producción) |
| V13 Configuración | `.env` 600, `/docs` apagado en producción | devops-mcp / BE-B | Sí | Parcial (sin vault) |
| V14 Protección de datos | Spec 021 (baja limpia), `no-store`, logs sin PII | modelador-mongo, dev-go | Sí | Parcial (T031 sin desplegar) |
| V15 Código y arquitectura | Prueba de arquitectura, SCA, SBOM | dev-go, revisor-constitucion | Sí | Parcial (sin STRIDE) |
| V16 Registro y errores | Eventos C-02, sobre de error con `requestId` | dev-go, devops-mcp | Sí | Parcial (sin auditoría inmutable) |
| V17 WebRTC | No se usa | — | N/A | N/A |

### 3.3 OWASP Top 10:2025

| ID | Evidencia | Responsable | Resultado |
|---|---|---|---|
| A01 Control de acceso roto | 401 en 64/64, 403 admin 6/6, IDOR 27/27 (con #138–#139) | dev-go, qa-go | Parcial (sin prueba de enumeración ni lógica) |
| A02 Configuración insegura | Cabeceras, `/docs` apagado | devops-mcp | Parcial (HSTS producción, `.env`, sin Trusted Launch) |
| A03 Cadena de suministro | cosign, SBOM, digest en staging | devops-mcp | Parcial (producción sin verificación) |
| A04 Fallas criptográficas | argon2id, TLS externo | dev-go, devops-mcp | Parcial (sin TLS interno, HS256 compartido) |
| A05 Inyección | Cuerpos tipados, validación, fuzz | dev-go, qa-go | Parcial (NoSQLi/XSS sin prueba) |
| A06 Diseño inseguro | Specs primero, contrato, cierre en falla | revisor-constitucion | Parcial (sin modelo de amenazas, sin MFA) |
| A07 Fallas de autenticación | argon2id, límites, rotación | dev-go | No cumple (sin MFA para admin) |
| A08 Integridad de software y datos | Firma y atestado en staging | devops-mcp | Parcial |
| A09 Registro y alertas | Eventos y evaluador probados | devops-mcp, dev-go | Parcial (recepción sin acreditar) |
| A10 Condiciones excepcionales | `Recover`, sobre de error, 503 con Redis caído, fuzz sin pánicos | dev-go, qa-go | Parcial |

### 3.4 OWASP MASVS v2

La app móvil está fuera de este repositorio: todo lo del cliente queda **Sin evidencia — app fuera del repo**.

| Grupo | Lo que sostiene el backend | Resultado servidor | Resultado app |
|---|---|---|---|
| STORAGE | Refresh opaco con hash; baja limpia (021) | Cumple | Sin evidencia |
| CRYPTO | JWT, argon2id, QR de 32 bytes aleatorios | Cumple | Sin evidencia |
| AUTH | Revocación ≤60 s, rotación, límites; sin MFA | Parcial | Sin evidencia |
| NETWORK | TLS ≥1.2; pinning posible sin estrategia de rotación | Parcial | Sin evidencia |
| PLATFORM | — | N/A | Sin evidencia |
| CODE | SAST, SCA, firma de la imagen | Parcial | Sin evidencia |
| RESILIENCE | Sin Play Integrity | No cumple | Sin evidencia |
| PRIVACY | Baja limpia, retención 12 meses; sin inventario ARCO | Parcial | Sin evidencia |

### 3.5 Altas abiertas (0 críticas explotables sin credenciales)

1. `.env` antiguo en el historial público (blob `36f7ffe6`, P-3 sin ejecutar); el paso 4 de la rotación P-2 sin verificar.
2. Sin MFA para administradores (spec 019 en borrador).
3. Producción se despliega sin `cosign verify` ni digest (018-T019 bloqueada).
4. Tráfico VM2 → MongoDB/Redis sin TLS dentro de la VNet.
5. Secretos en `.env` de las VMs sin Key Vault; JWT HS256 con un secreto compartido.
6. Detección sin acreditar: alertas sin recepción real (C-10), sin `audit_log` ni logs centralizados.

Medias relevantes: HSTS ausente en producción; VMs ARM sin Trusted Launch; SSH por NAT a un CIDR; un solo nodo de datos; mutación de `sanctions/domain` bajo el umbral.

## 4. Pruebas ejecutadas en local (SHA `9062500`, datos sintéticos)

| Paso | Comando | Resultado |
|---|---|---|
| Formato | `gofmt -l .` | OK, vacío |
| Módulos y vet | `go mod verify`, `go vet ./...` | OK |
| Lint | `golangci-lint run ./...` v2.15.0 con `.golangci.yml` | OK, 0 avisos |
| Unitarias | `go test -race -covermode=atomic ./...` (golang:1.26.11 en podman) | OK: 103 paquetes, 0 FAIL, 75,6 %; domain 98,65 %, usecase 96,51 % |
| Integración | `go test -race -tags=integration ./...` (testcontainers con podman) | 107 OK; 2 FAIL ambientales (`git grep` sin `.git` en el contenedor) que pasaron al repetir en una copia con repo propio |
| Contrato | Bundle OpenAPI vs `docs/openapi.yaml` (redocly 1.34.5); `internal/adapter/http/contract` | OK, sin diferencias |
| Seguridad Go | `routes_security_test`, middleware, `platform/security`, revocación, IDOR | OK |
| Node | `node --test` policy, project, security-controls, security-readiness | 49/49 OK |
| Python | `python -I -m unittest` scan_archives, trace | 23/23 OK |
| Historial | `scan-archives.py --history --baseline` | OK: 0 hallazgos nuevos, 1 conocido (`repo11.tgz`, P-3) |
| SCA | `govulncheck` v1.9.0 con Go 1.26.11 | OK, sin vulnerabilidades (con Go local 1.26.10 aparece GO-2026-6859: toolchain local desfasado, no del repo) |
| Secretos | `gitleaks` dir y `--all` (273 commits) | OK, sin fugas (versión local no verificada contra la 8.30.1 de CI) |
| Trivy, CodeQL, ZAP | No se lanzaron en local | Cubiertos por CI |
| Mutación | Corrida programada [45048990555](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/45048990555) (2026-11-22) | **FALLO**: `internal/sanctions/domain` 73,7 % de eficacia (umbral 75 %). Corregido en el PR #141 (eficacia 100 %, workflow Mutation 46200918467 verde) |

## 5. SPEC-021 en copia aislada

Respaldo `vaiven/backups/staging/vaiven_staging_20261128T192302Z.archive.gz.enc` restaurado en una red podman aislada (mongo:7 replica set de 1 nodo, redis:7), con binarios de `9062500` y `.env` sintético. No se tocó Azure.

| Paso | Resultado |
|---|---|
| Restauración | 1955 documentos, 0 diferencias de conteo en 19 colecciones (el respaldo no publica `sha256`) |
| `verify-no-nulls` antes | 542 null en 6 colecciones (bookings, conversations, items, notifications, refresh_tokens, users) |
| Índices | 51 OK tras arrancar la API (3 faltaban en el respaldo y los crea la API al arrancar) |
| Dry-run | 330 documentos cambiarían (incluye fixtures clonados) |
| Apply | 330 modificados; conteos sin cambios (solo `$unset`) |
| `verify-no-nulls` después | **0** (exit 0) |
| Segunda pasada | **0 cambios** (idempotente) |
| HTTP antes/después | **0 diferencias estructurales** en 21 capturas y 0 incumplimientos del OpenAPI: nullable sigue en `null`, arreglos en `[]`, `nextCursor` igual, estados históricos con 200 |
| Baja | Contraseña errónea 403; con reservas activas 409; sin reservas 204. Contraparte: 70/70 lecturas con 200, «Cuenta eliminada», chat con 409. `verify-no-nulls` sigue en 0 |
| `enforce-validators` (dry-run) | 18/19 colecciones pasarían a estricto; no se aplicó |
| Limpieza | Contenedores, red, volúmenes, respaldo descifrado y secretos temporales borrados |

Limitaciones: creación de objetos y calificación por API no probadas (requieren Cloudinary real); cuentas sintéticas con datos clonados.

Estado en los entornos reales (solo lectura, `verify-no-nulls`): staging nuevo **542 null**, producción nueva (base restaurada) **24 null**. La migración, el endurecimiento de validadores y cualquier restauración **requieren aprobación explícita por entorno** y pasan por devops-mcp.

## 6. Pasada en cuatro dispositivos (diseño; todo pendiente)

Ningún dispositivo ni build de la app estuvo disponible para esta evaluación. Todas las celdas quedan **PENDIENTE**.

| Dispositivo | Cuenta | Plataforma | Build actual | Build candidata |
|---|---|---|---|---|
| D1 | A | Android (pendiente de definir) | PENDIENTE | PENDIENTE |
| D2 | A, segunda sesión | iOS (pendiente de definir) | PENDIENTE | PENDIENTE |
| D3 | B | Android | PENDIENTE | PENDIENTE |
| D4 | C | iOS | PENDIENTE | PENDIENTE |

| # | Caso | Dispositivos | Resultado esperado | Resultado |
|---|---|---|---|---|
| 1 | Perfil: ver y editar; campos ausentes, `null` y presentes (`phone`, `ratingAverage`) | D1–D4 | Sin cierres; `null` se muestra vacío | PENDIENTE |
| 2 | Objeto con fotos; reserva B → A; aceptar | D1, D3 | Estados coherentes en ambas | PENDIENTE |
| 3 | Chat A–B; reinicio de la app y reconexión | D1, D3 | Mensajes sin duplicar; no leídos correctos | PENDIENTE |
| 4 | Baja de A con reserva activa | D1 | 409 con mensaje claro; sesión sigue | PENDIENTE |
| 5 | Baja de A sin reservas | D1 | 204; D2 (segunda sesión de A) recibe 401 en ≤60 s y vuelve al login sin cierre | PENDIENTE |
| 6 | B y C tras la baja de A: reservas, chat, calificaciones, incidencias | D3, D4 | «Cuenta eliminada», chat cerrado (409), sin 5xx, foto ausente tolerada | PENDIENTE |
| 7 | Sesión revocada por logout en D1 | D1, D2 | D2 pide login sin cierre | PENDIENTE |
| 8 | Tokens: almacenamiento seguro (Keystore/Keychain), sin cookies | D1–D4 | Tokens fuera de almacenamiento plano | PENDIENTE |
| 9 | SMTP (solo si se habilita en staging): verificación, recuperación, revocación de sesiones al cambiar contraseña | D1, D2 | Código llega; sesiones viejas revocadas | PENDIENTE (SMTP apagado) |
| 10 | IA (solo si se habilita): entrada normal en español, datos sintéticos, salida válida, permisos, proveedor caído → degradación | D3 | Respuesta válida o error controlado, sin cierre | PENDIENTE |

Criterio de aprobación: 0 cierres y 0 respuestas 5xx inesperadas en los cuatro dispositivos, con captura de pantalla y `requestId` de cada error.

## 7. Plan priorizado

| # | Control | Puntos | Costo | Responsable / spec | Estado |
|---|---|---|---|---|---|
| 1 | Rotación y limpieza de secretos expuestos (P-3, push protection, cerrar P-2 paso 4, secretos nuevos en la cuenta nueva) | +1 | USD 0 | BE-B + admin del repo; remediación §5 | Requiere aprobación |
| 2 | MFA TOTP obligatorio para admin, step-up, sesiones por dispositivo | +3 | USD 0 | BE-A; spec 019 (falta aprobarla y escribir plan/tasks) | Requiere aprobación |
| 3 | HSTS en producción (`max-age` ≥1 año tras ventana corta) | +1 | USD 0 | BE-A (C-01) | Requiere aprobación |
| 4 | `cosign verify` por digest en producción o workflow de producción con OIDC | +2 | USD 0 | BE-B, devops-mcp; 018-T019 | Requiere aprobación |
| 5 | TLS interno en MongoDB (`requireTLS`) y Redis (`rediss`, ACL) | +1,5 | USD 0 | BE-B, devops-mcp, modelador-mongo | Requiere aprobación |
| 6 | Auditoría y alertas: `audit_log` con cadena de hash, C-10 acreditado, suplente y simulacro | +3,5 | USD 0 | BE-B; spec 020 T008–T014 | Requiere aprobación |
| 7 | Pentest manual (NoSQLi, XSS, lógica, enumeración), ZAP con admin, Semgrep, Checkov/PSRule | +8 | USD 0 | qa-go, BE-B | Requiere aprobación |
| 8 | Key Vault con identidad administrada; ES256 con `kid` | +3,5 | ≈ USD 1/mes | BE-B, devops-mcp | Presupuesto |
| 9 | Log Analytics (90 días) con reglas | +2 | USD 0–10/mes | devops-mcp | Presupuesto |
| 10 | WAF en el borde (Cloudflare gratuito + dominio propio) | +1 | ≈ USD 1/mes + USD 10–15/año | Equipo; enmienda Art. XIV.4 | Presupuesto |
| 11 | VMs x86 con Trusted Launch | +1 | ≈ USD 30–70/mes por VM | devops-mcp | Presupuesto |
| 12 | Segundo y tercer nodo de MongoDB | +1 | ≈ USD 10–25/mes por nodo | BE-B, devops-mcp | Presupuesto |
| 13 | Pentest externo | +1,5 | ≈ USD 2 000–6 000 una vez (cotizar) | Responsable | Presupuesto |

Proyección: 61 → ≈ 73 con 1–6 (USD 0) → ≈ 81 con 7 → **≈ 90–92 solo con 8–13**. Superar 91 exige casi todo, incluido el pentest externo. Una tarea y un PR por control aprobado, siguiendo la spec y su dueño.

## 8. Reversión

- Migración de null: solo `$unset`, sin borrado; respaldo cifrado previo en Cloudinary (staging `…T192302Z`, producción `…T192228Z`) restaurable con `scripts/restore.sh`. Probado en la copia aislada (§5).
- PR de pruebas #138–#140: solo `*_test.go`; se revierten con `git revert` sin efecto en ejecución.
- Despliegue de staging: `Deploy staging` con `action: rollback` (recorre las 2 VMs); `remote-deploy.sh` vuelve a la imagen anterior si el arranque falla.
- Cuenta vieja: VM `vm-vaiven` sigue encendida como plan de vuelta atrás.

## 9. Bloqueos y riesgos residuales

Bloqueos para ≥91/100: controles 8–13 del plan, que requieren presupuesto o pago por uso (el crédito de la cuenta vieja vence ≈ 2026-12-02); aprobación de la spec 019; app móvil y dispositivos no disponibles.

Riesgos residuales: VM1 es punto único de fallo para datos y certificado; ZAP, fuzz y pentest son autoevaluación; la app móvil no se evaluó (MASVS sin evidencia); el JSON devuelve `null` en campos opcionales por contrato y la app debe tolerarlos.

## 10. Decisión

| Criterio GO | Staging | Producción |
|---|---|---|
| Puntuación ≥91/100 | ✗ 61/100 | ✗ 61/100 |
| 0 altas o críticas abiertas | ✗ 6 altas (§3.5) | ✗ 6 altas |
| Pruebas obligatorias aprobadas | ✗ mutación con fallo abierto hasta fusionar el PR #141; null en la base (542) | ✗ sin desplegar; 24 null |
| 0 cierres ni 5xx en 4 dispositivos | ✗ sin evidencia (§6) | ✗ sin evidencia |
| **Decisión** | **NO-GO** | **NO-GO** |

Evidencias que faltan para reconsiderar: (1) corrida verde de mutación tras fusionar el PR #141; (2) `verify-no-nulls` = 0 en cada entorno tras la migración aprobada; (3) resultados de los 10 casos en D1–D4 con builds actual y candidata; (4) corrida de ZAP isolated sobre el SHA a liberar; (5) cierre de las 6 altas; (6) ≥91/100 recalculado con evidencia.

## Anexo A. Matriz por operación

| # | Método y ruta | Prot. | Spec | Unit | Integ. | Seg. | Disp. |
|---|---|---|---|---|---|---|---|
| 1 | GET /healthz | no | 002 | D | — | I | smoke |
| 2 | GET /readyz | no | 002 | D | D | I | smoke |
| 3 | GET /api/v1/meta | no | 002 | D | D (incidental) | I | smoke |
| 4 | POST /auth/register | no | 003 | D | D | 429 D, VAL D | e2e |
| 5 | POST /auth/login | no | 003 | D | D | 429 D, VAL D | e2e |
| 6 | POST /auth/refresh | no | 003 | D | D | 429 I, VAL D | pend. |
| 7 | POST /auth/logout | no | 003 | D | D | VAL D | pend. |
| 8 | POST /auth/email-verification/request | sí | 023 | D | D | 401 D, 429 D (#140) | pend. |
| 9 | POST /auth/email-verification/confirm | sí | 023 | D | D | VAL D, 429 D (#140) | pend. |
| 10 | POST /auth/password-reset/request | no | 023 | D | D | 429 D | pend. |
| 11 | POST /auth/password-reset/confirm | no | 023 | D | D | VAL D, 429 D (#140) | pend. |
| 12 | GET /me | sí | 003 | D | D | 401 D | pend. |
| 13 | PATCH /me | sí | 003 | D | D | VAL D | pend. |
| 14 | DELETE /me | sí | 003/021 | D | D | VAL D, 403 D | e2e |
| 15 | GET /users/{id} | sí | 003 | D | D | 401 D | pend. |
| 16 | POST /ai/listing-suggestions | sí | 014 | D | D | 401, 429, VAL D | pend. |
| 17 | POST /ai/assistant/messages | sí | 014 | D | D | 401, 429, VAL D | pend. |
| 18 | DELETE /ai/assistant/conversations/{id} | sí | 014 | D | D | IDOR D | pend. |
| 19 | GET /recommendations | sí | 015 | D | D | VAL D, 429 D (#140) | pend. |
| 20 | POST /recommendations/events | sí | 015 | D | D | 401, 429, VAL D | pend. |
| 21 | DELETE /recommendations/history | sí | 015 | D | D | 429 D (#140) | pend. |
| 22 | POST /uploads/signature | sí | 004 | D | D | 401, 429, VAL D | pend. |
| 23 | GET /items | sí | 006 | D | I (helpers) | 401, VAL D | pend. |
| 24 | POST /items | sí | 005 | D | D | 401, 403, VAL D | pend. |
| 25 | GET /items/price-suggestion | sí | 005 | D | D | VAL D | pend. |
| 26 | GET /items/{id} | sí | 005 | D | D | IDOR D | pend. |
| 27 | PATCH /items/{id} | sí | 005 | D | D | IDOR, VAL D | pend. |
| 28 | DELETE /items/{id} | sí | 005 | D | D | IDOR D | pend. |
| 29 | POST /items/{id}/pause | sí | 005 | D | D | IDOR D | pend. |
| 30 | POST /items/{id}/resume | sí | 005 | D | D | IDOR D | pend. |
| 31 | GET /me/items | sí | 005 | D | D | IDOR, VAL D | e2e |
| 32 | GET /categories | sí | 005 | D | D | I | pend. |
| 33 | GET /items/{id}/quote | sí | 007 | D | D | 403, VAL D | e2e |
| 34 | POST /bookings | sí | 007 | D | D | 403, VAL D | e2e |
| 35 | GET /bookings/{id} | sí | 007 | D | D | 401, IDOR D | pend. |
| 36 | GET /me/bookings | sí | 007 | D | D | IDOR, VAL D | pend. |
| 37 | POST /bookings/{id}/accept | sí | 007 | D | D | IDOR, VAL D | pend. |
| 38 | POST /bookings/{id}/reject | sí | 007 | D | D | 401, IDOR, VAL D | pend. |
| 39 | POST /bookings/{id}/cancel | sí | 007 | D | D | 401, IDOR, VAL D | e2e |
| 40 | POST /bookings/{id}/meeting-point | sí | 007 | D | D | IDOR, VAL D | pend. |
| 41 | GET /conversations | sí | 008 | D | D | 401, IDOR, VAL D | e2e |
| 42 | GET /conversations/unread-count | sí | 008 | D | D | IDOR D | e2e |
| 43 | GET /conversations/{id}/messages | sí | 008 | D | D | IDOR, VAL D | e2e |
| 44 | POST /conversations/{id}/messages | sí | 008 | D | D | IDOR, 429, VAL D | e2e |
| 45 | POST /conversations/{id}/read | sí | 008 | D | D | IDOR D | e2e |
| 46 | PUT /bookings/{id}/delivery/evidence | sí | 009 | D | D | 401, IDOR, VAL D | pend. |
| 47 | POST /bookings/{id}/delivery/qr | sí | 009 | D | D | 401 D, IDOR D (#138) | pend. |
| 48 | POST /bookings/{id}/delivery/confirm | sí | 009 | D | D | 401, 403, VAL D | pend. |
| 49 | GET /bookings/{id}/delivery | sí | 009 | D | D | 401, IDOR D | pend. |
| 50 | PUT /bookings/{id}/return/evidence | sí | 009 | D | D | 401, 403 D | pend. |
| 51 | POST /bookings/{id}/return/qr | sí | 009 | D (#138) | D | 401 D, IDOR D (#138) | pend. |
| 52 | POST /bookings/{id}/return/confirm | sí | 009 | D | D | 401, 403, VAL D | pend. |
| 53 | GET /bookings/{id}/return | sí | 009 | D | D (#138) | 401 D, IDOR D (#138) | pend. |
| 54 | POST /bookings/{id}/payments/{stage}/report | sí | 009 | D | D | 401, IDOR, VAL D | pend. |
| 55 | POST /bookings/{id}/payments/{stage}/confirm | sí | 009 | D | D | 401, 403, VAL D (#138), concurrencia (#138) | pend. |
| 56 | POST /bookings/{id}/ratings | sí | 010 | D | D | 401, IDOR, VAL D | pend. |
| 57 | GET /bookings/{id}/rating-status | sí | 010 | D | D | 401, IDOR D (#139) | pend. |
| 58 | GET /users/{id}/ratings | sí | 010 | D | D | 401, VAL D | pend. |
| 59 | POST /bookings/{id}/incidents | sí | 010 | D | D | 401, IDOR D (#139), VAL D | pend. |
| 60 | GET /incidents/{id} | sí | 010 | D | D | IDOR D | pend. |
| 61 | GET /me/incidents | sí | 010 | D | D | VAL D | pend. |
| 62 | GET /admin/incidents | admin | 010 | D | D | 401, 403 D | pend. |
| 63 | POST /admin/incidents/{id}/notes | admin | 010 | D | D | 401, 403 D (#139) | pend. |
| 64 | POST /admin/incidents/{id}/close | admin | 010 | D | D | 401, 403 D | pend. |
| 65 | POST /admin/users/{id}/sanctions | admin | 010 | D | D | 401, 403, VAL D | pend. |
| 66 | GET /me/notifications | sí | 011 | D | D | 401, IDOR, VAL D | pend. |
| 67 | GET /me/notifications/unread-count | sí | 011 | D | D | IDOR D | pend. |
| 68 | POST /me/notifications/read | sí | 011 | D | D | IDOR, VAL D | pend. |
| 69 | POST /me/push-tokens | sí | 011 | D | D | VAL D | pend. |
| 70 | DELETE /me/push-tokens | sí | 011 | D | D | IDOR, VAL D | pend. |
| 71 | POST /reports | sí | 011 | D | D | 401, IDOR, VAL D | pend. |
| 72 | GET /admin/reports | admin | 011 | D | D | 401, 403, VAL D | pend. |
| 73 | POST /admin/reports/{id}/resolve | admin | 011 | D | D | 401, 403, VAL D | pend. |

Todas las protegidas tienen además 401 indirecto (576 subtests de `TestProtectedOperationsRequireSession`) y las 6 de administración, 403 indirecto (`TestAdminOperationsRejectUsers`). «e2e» = `scripts/chat-e2e.ps1` contra entorno real; «smoke» = `scripts/smoke.sh`; «pend.» = sin prueba de dispositivo.
