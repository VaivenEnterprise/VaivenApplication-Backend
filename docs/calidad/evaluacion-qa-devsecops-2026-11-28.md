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
| 33 | Caching / Rate limiting / Middleware / Pagination / Indexing / JSON / Compression | Sí / Sí / Sí (9 en cadena) / Sí (cursor) / Sí (51) / Sí / Payload compression: sí (gzip, excluye autenticación) | `internal/adapter/http/router.go`, `middleware/compress.go` | Código | Compresión encendida por omisión (T060) |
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

### 2.1 Prueba conjunta de los PR #138 a #142

| Dato | Valor |
|---|---|
| Rama de integración (sin PR, solo para probar) | `test/SPEC-20-T023` = `develop` 9062500 + `test/SPEC-20-T016` (#138) + `T017` (#139) + `T018` (#140) + `T021` (#141) + `docs/SPEC-20-T022` (#142) |
| SHA conjunto | `017afc85839ed26013b536aa472dbfd4b49e2476` |
| Conflictos | **Ninguno**. `specs/020-auditoria-pruebas/tasks.md` se fusiona solo (cada PR inserta su tarea en un punto distinto; 0 marcadores de conflicto). Observaciones: T021 queda después de T015 en «Cierre» y los números T019 y T020 no se usan |
| CI sobre el SHA conjunto | [46201774410](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46201774410): Quality, Secrets, Policy, Image scan and SBOM, CodeQL y Required checks en verde |
| Quality y Required checks por PR | #138, #139 y #140: verde. #141: verde (Mutation de la rama [46200918467](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46200918467) verde) |

Mutación sobre el SHA conjunto: [46201776545](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46201776545), dos intentos, **ambos en fallo**, por otro paquete:

| Corrida | `internal/sanctions/domain` | `internal/reco/domain/model` |
|---|---|---|
| `develop` 9062500 ([46203407303](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46203407303)) | 73,7 % ✗ | 0 eliminados, 147 agotados → 0 % ✗ |
| Rama de #140 ([46203409634](https://github.com/VaivenEnterprise/VaivenApplication-Backend/actions/runs/46203409634)) | 73,7 % ✗ | 1 eliminado, 146 agotados → 100 % ✓ |
| SHA conjunto 017afc8, intentos 1 y 2 | **100 % ✓** (19 eliminados, 0 vivos) | 0 eliminados, 147 agotados → 0 % ✗ |

Conclusiones:

- **Hallazgo de `sanctions/domain`: cerrado sobre el SHA integrado** (eficacia 100 %, cobertura de mutantes 79,2 %).
- **Hallazgo nuevo (medio, preexistente): la puerta de mutación es intermitente en `internal/reco/domain/model`.** Casi todos sus mutantes agotan el tiempo; cuando ninguno se elimina, `scripts/mutation.sh` calcula eficacia `0/0` y la reporta como 0 %. También falla en `develop` sin ningún PR, así que no lo causan #138–#142. Propuesta (requiere aprobación, PR aparte): tratar «todos agotados» como resultado explícito y ajustar el coeficiente de tiempo o el alcance de ese paquete. Hasta entonces la corrida de mutación completa no puede quedar en verde.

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
Ninguna se cierra en este informe; las seis siguen abiertas y la línea base sigue en **61/100** hasta que haya evidencia nueva.

| # | Alta | Responsable | Spec / PR | Prueba de cierre | Costo estimado |
|---|---|---|---|---|---|
| H1 | `.env` antiguo en el historial público (blob `36f7ffe6`, P-3 sin ejecutar); paso 4 de P-2 sin verificar | BE-B + administrador del repo; `gestor-repo` para el PR | `docs/seguridad/remediacion-2026-11.md` §5 (P-3); PR de limpieza de historial (por abrir) | `git cat-file -e 36f7ffe6` falla en todas las ramas y refs de PR; `scan-archives.py --history` sin baseline da 0; push protection activo (captura de *Settings → Code security*); P-2 paso 4: `refresh` + `GET /me` = 200 con el secreto nuevo | USD 0 |
| H2 | Sin MFA para administradores | BE-A (`dev-go`, `qa-go`); MOB para la app | Spec 019 (Borrador: aprobar y escribir plan y tasks); un PR por fase | Integración: admin sin segundo factor → 403 en las 6 rutas `/admin/*`; con TOTP válido → 200; ZAP con persona admin | USD 0 |
| H3 | Producción se despliega sin `cosign verify` ni digest | BE-B, `devops-mcp` | 018-T019 (bloqueada); PR sobre `scripts/deploy-production.sh` o workflow de producción | Despliegue de producción que verifica firma y atestado por digest; dos pruebas negativas (imagen sin firma y firmante ajeno) rechazadas antes de tocar la VM; URL de la corrida | USD 0 |
| H4 | Tráfico VM2 → MongoDB/Redis sin TLS dentro de la VNet | BE-B, `devops-mcp`, `modelador-mongo` | Plan bancario §3.5; spec nueva o enmienda de la 018 (por definir) | `requireTLS` en Mongo y `rediss://` con ACL; conexión en claro desde VM2 rechazada; `/readyz` = ready en las 2 VMs; evidencia de TLS en 27017 y 6379 | USD 0 (certificados propios) |
| H5 | Secretos en `.env` de las VMs sin Key Vault; JWT HS256 con secreto compartido | BE-B, `devops-mcp` (vault); BE-A (ES256) | Plan bancario fase B; spec por definir | Ningún secreto en `/opt/vaiven/*/.env` (solo referencias); la API lee de Key Vault con identidad administrada; rotación del JWT sin corte (con `kid`) demostrada | ≈ USD 1/mes (Key Vault) |
| H6 | Detección sin acreditar: alertas sin recepción real (C-10), sin `audit_log` ni logs centralizados | BE-B, `JosephYanez27`; `devops-mcp` | Spec 020 T008–T014 (fase 2 se desbloquea con la 021 en develop) | Corrida sintética A1–A6 con recepción confirmada y hora; `audit_log` con cadena de hash y prueba de manipulación detectada; suplente y simulacro con acta | USD 0 (Log Analytics opcional: USD 0–10/mes) |

Medias relevantes: HSTS ausente en producción; VMs ARM sin Trusted Launch; SSH por NAT a un CIDR; un solo nodo de datos.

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
## 5. SPEC-021: prueba en copia aislada y preparación de staging

**Probar no es autorizar.** La copia aislada demuestra que la migración funciona sobre una réplica de los datos; **no** autoriza a aplicarla. Aplicar en staging, endurecer validadores o restaurar requiere una decisión explícita por entorno (sección 11). En producción no se preparó ni se ejecutó nada.

### 5.1 Respaldo de referencia

| Dato | Valor | Evidencia |
|---|---|---|
| Respaldo | `vaiven/backups/staging/vaiven_staging_20261128T192302Z.archive.gz.enc` (64 048 bytes, AES-256-CBC con PBKDF2) | `ls` en `/opt/vaiven/backup/staging/` de la VM que lo generó |
| SHA-256 registrado al generarlo | `27f638846511e0ec1077b11d3215b1730f24d20a52a926a44ce36e2be853e9de` | `.sha256` escrito por `scripts/backup.sh` el 2026-11-28 19:23:05 UTC |
| SHA-256 de la copia fuera de la VM (Cloudinary) | Idéntico | Descarga firmada en `vaiven1-vm` y `sha256sum` (lectura; el temporal se borró) |
| Manifiesto | 19 colecciones, 1 955 documentos | `.counts.json` |
| Estado actual de staging | Conteos idénticos al manifiesto en las 19 colecciones | `admin verify-no-nulls` en vivo (solo lectura) |

El respaldo sube su manifiesto a Cloudinary pero no su `.sha256`; el registro vive en la VM que lo generó. Recomendación: que `backup.sh --offsite` suba también el `.sha256`. Que los conteos coincidan no prueba que el contenido sea idéntico (por ejemplo, `readAt` o la rotación de refresh tokens): por eso el paso 1 de la aplicación (§11) es un respaldo nuevo inmediatamente antes de migrar.

### 5.2 Copia aislada (local, red podman sin salida)

| Paso | Resultado |
|---|---|
| Restauración del respaldo de §5.1 | 1 955 documentos, 0 diferencias de conteo en 19 colecciones |
| `verify-no-nulls` antes | 542 null en 6 colecciones |
| Índices | 51 OK tras arrancar la API |
| Dry-run y apply | 330 documentos (incluye fixtures clonados); conteos sin cambios (solo `$unset`) |
| `verify-no-nulls` después | **0** (exit 0) |
| Segunda pasada | **0 cambios** (idempotente) |
| HTTP antes/después | **0 diferencias estructurales** en 21 capturas; 0 incumplimientos del OpenAPI. Nullable sigue en `null`, arreglos en `[]`, `nextCursor` igual, estados históricos con 200 |
| Baja | 403 contraseña errónea; 409 con reservas activas; 204 sin reservas. Contraparte 70/70 lecturas con 200, «Cuenta eliminada», chat 409 |
| `enforce-validators` | Dry-run: 18/19 colecciones pasarían a estricto. **No aplicado** |
| Limpieza | Contenedores, red, volúmenes, respaldo descifrado y secretos temporales borrados |

Limitaciones: creación de objetos y calificación por API no probadas en la copia (requieren Cloudinary real); cuentas sintéticas con datos clonados.

### 5.3 Dry-run en staging (solo lectura, `vaiven1-vm`, imagen `vaiven-api:9062500`)

| Colección | Revisados | Con null | Cambiaría | Campos a quitar |
|---|---|---|---|---|
| bookings | 18 | 15 | 15 | 173 |
| conversations | 16 | 4 | 4 | 4 |
| items | 28 | 15 | 15 | 19 |
| notifications | 62 | 20 | 20 | 20 |
| refresh_tokens | 183 | 161 | 161 | 188 |
| users | 61 | 61 | 61 | 138 |
| Otras 14 colecciones | — | 0 | 0 | 0 |
| **Total** | | | **276 documentos** | **542 campos** |

- **Rutas sin soporte: ninguna** (el dry-run terminó con código 0; con rutas sin soporte sale con 1).
- Rutas BSON con null (26): `bookings.{affectedBy, cancelReason, cancelledBy, conversationId, delivery, delivery.confirmedAt, delivery.confirmedById, delivery.qr.usedAt, expiresAt, itemSnapshot.usageRules, lateAt, meetingPoint, payments[].confirmedAt, payments[].reportedAt, payments[].reportedNote, rejectReason, return}`, `conversations.lastMessage`, `items.{usageRules, zone.neighborhood}`, `notifications.readAt`, `refresh_tokens.{revokedAt, usedAt}`, `users.{deactivatedAt, phone, suspendedUntil}`. Las mismas que en la copia aislada.
- Índices en staging: 51 correctos, 0 faltantes, 0 sobrantes, 0 incompatibles.
- Diferencias de contrato esperadas: **0**. Todas las rutas son campos opcionales que el OpenAPI declara nullable y que la API sigue serializando como `null` aunque el documento no tenga el campo (probado en §5.2).

### 5.4 Reversión

- La migración solo hace `$unset` de campos con valor `null`: no borra documentos ni cambia valores no nulos. Un documento sin el campo y uno con `null` se leen igual en la API (§5.2).
- Vuelta atrás completa: restaurar el respaldo tomado justo antes de aplicar (§11, paso 1) sobre una base vacía, con `scripts/restore.sh --into staging` tras vaciar `vaiven_staging`. También es una escritura y requiere su propia aprobación.
- Evidencia de que la reversión funciona: la restauración del respaldo de §5.1 en la copia aislada dio 0 diferencias de conteo.

Producción: base restaurada con **24 null** (`refresh_tokens`, `users`). No se preparó nada más: requiere su propia autorización.

### 5.5 Aplicación en staging (autorizada el 2026-11-28; ejecutada el 2026-11-29 00:00–00:05 UTC)

Autorización: solo staging, con el procedimiento de §11. Producción y `enforce-validators` quedaron fuera.

| Paso | Resultado | Evidencia |
|---|---|---|
| 1. Respaldo nuevo | `vaiven/backups/staging/vaiven_staging_20261128T235949Z.archive.gz.enc` (64 496 bytes); SHA-256 registrado `7a869238f60028be806e60eeb5c95a84c4a5e902246eefaea84b5474e089baea` = recalculado; copia en Cloudinary | `scripts/backup.sh staging --offsite` en `vaiven1-vm` |
| 1b. Restauración de verificación | SHA-256 verificado; 20 colecciones, 0 diferencias; base temporal `vaiven_restore_check` borrada | `scripts/restore.sh <ruta local>` |
| 2. Dry-run repetido | Idéntico a §5.3: 276 documentos, 0 rutas sin soporte | `admin migrate-remove-nulls` |
| 2b. Estructura HTTP antes | 31 respuestas con una cuenta QA sintética creada después del respaldo; 0 5xx | Script temporal en la VM (solo estructura, sin valores; borrado) |
| 3. Apply | **276 documentos modificados** en 6 colecciones; exit 0 | `--apply --backup-ref cloudinary:…T235949Z.archive.gz.enc` |
| 4. Verificación | `verify-no-nulls`: **0 null en 20 colecciones** (exit 0); segunda pasada: **0 cambios**; índices: 51 correctos | `admin verify-no-nulls`, `admin migrate-remove-nulls`, `admin indexes` |
| 5. Contrato HTTP | Estructura después = antes: **0 diferencias en 31 respuestas**; 0 5xx | Mismo script |
| 5b. Smoke | `/healthz`, `/readyz`, `/api/v1/meta` (9062500) y 404 con sobre: todo OK | `scripts/smoke.sh https://vaiven-api.westus2.cloudapp.azure.com:8443` |
| 6. Limpieza | Baja de la cuenta QA: **500** (ver H7); credenciales temporales borradas de la VM | Log de la API, `requestId=a157e86fb9640e7e3ceaf28468053986` |

Resultado de la migración: **aplicada y verificada**. No hizo falta revertir. Respaldo de vuelta atrás: el del paso 1.

**H7 (alta, preexistente, descubierta en el paso 6): la baja de cuenta responde 500 en staging.**

- Causa: el validador `$jsonSchema` de `users` en staging es el anterior a la spec 021 (`validationLevel=moderate`, `validationAction=error`) y exige `passwordHash`, `role`, `ratingSum` y `ratingCount`. El código actual da de baja con `$unset` de esos campos (spec 021) y Mongo rechaza la escritura: `Document failed validation … missingProperties: [passwordHash, …]`.
- No la causa la migración de null: la cuenta QA era nueva y no tenía null. Cualquier `DELETE /me` en staging falla desde que corre el código de la 021 con el validador viejo.
- La API no actualiza el validador al arrancar porque el usuario `vaiven_app` solo tiene lectura y escritura. Lo actualiza `admin enforce-validators --apply` (tarea 021-T031), que no estaba autorizado.
- La transacción se revirtió por completo: la cuenta QA sigue `active`, sin `deletionPending`, y `deletion_jobs` = 0. La cuenta QA (`displayName` «QA SPEC-021», correo `@example.com`) queda activa con contraseña aleatoria ya destruida; se dará de baja cuando se corrija H7.
- La copia aislada (§5.2) dio 204 porque ahí la API se conectó como root y pudo instalar el validador nuevo: diferencia de privilegios que restó fidelidad a la prueba. Corrección para próximas pruebas aisladas: usar un usuario con los mismos roles que `vaiven_app`.
- **Riesgo para producción:** desplegar `main` (incluye la 021) sin `enforce-validators` deja la baja de cuenta en 500 también ahí. Es condición previa del despliegue de producción.
- Responsable: BE-A/BE-B con `devops-mcp` y `modelador-mongo`; spec 021 T031. Prueba de cierre: `enforce-validators --apply` aprobado por entorno, `DELETE /me` = 204 con una cuenta sintética, `verify-no-nulls` = 0 y contraparte sin 5xx. Costo: USD 0.

**Corrección de H7 en staging (autorizada el 2026-11-29; solo staging).**

| Paso | Resultado | Evidencia |
|---|---|---|
| `enforce-validators --apply` con `vaiven_app` | 0 cambios: 18 colecciones omitidas por falta de `collMod` (requiere dbAdmin) | Salida del comando |
| Dry-run con usuario dbAdmin (`root`, contraseña solo por variable de entorno) | 0 null; 18 de 19 colecciones pasarían a estricto (`users` y `refresh_tokens`: «distinto»; `items`: tolerante) | Contenedor efímero con la imagen `vaiven-api:9062500`, según `docs/servicios.md` §9 |
| Apply con dbAdmin | **18 actualizadas, 1 sin cambios, 0 omitidas**; exit 0 | Ídem |
| Segunda pasada | 0 de 19 cambiarían (idempotente) | Ídem |
| Baja con cuenta sintética nueva | `DELETE /me` = **204** (`X-Request-Id: qa-h7-e5c17b31`); token revocado → 401; login posterior → 401 | Script temporal en la VM (borrado) |
| Estado final | `verify-no-nulls` = 0; 0 respuestas 5xx en los 3 minutos de la prueba | `admin verify-no-nulls`, log de la API |

Reversión: `admin enforce-validators --apply --tolerant` (vuelve al modo tolerante, con el mismo usuario dbAdmin).

H7 queda **cerrada en staging** y **abierta para producción**: antes de desplegar `main` en producción hay que correr, con aprobación propia, `migrate-remove-nulls` y `enforce-validators --apply --yes-production` con un usuario dbAdmin. Pendiente menor: la cuenta sintética «QA SPEC-021» sigue activa en staging (su contraseña aleatoria se destruyó al limpiar); se puede desactivar con un procedimiento de administración aprobado o dejarla, ya que no tiene datos.

## 6. Pasada en cuatro dispositivos (diseño; todo PENDIENTE)

Ningún dispositivo ni build estuvo disponible. **Ninguna celda está aprobada**; un caso omitido o sin evidencia queda PENDIENTE, nunca aprobado.

| Dispositivo | Cuenta | Plataforma | Build actual (versión/SHA) | Build candidata (versión/SHA) |
|---|---|---|---|---|
| D1 | A | Android (modelo por definir) | PENDIENTE | PENDIENTE |
| D2 | A, segunda sesión | iOS (modelo por definir) | PENDIENTE | PENDIENTE |
| D3 | B | Android | PENDIENTE | PENDIENTE |
| D4 | C | iOS | PENDIENTE | PENDIENTE |

Backend de prueba: staging `https://vaiven-api.westus2.cloudapp.azure.com:8443`, con la versión de `/api/v1/meta` anotada al inicio. Cada error se registra con captura y `requestId`.

| # | Caso | Disp. | Pasos | Esperado | Actual | Candidata |
|---|---|---|---|---|---|---|
| 1 | Crear objeto con fotos | D1 | A crea un objeto con 2 fotos (subida firmada a Cloudinary) | 201; fotos visibles en D3 al buscar | PENDIENTE | PENDIENTE |
| 2 | Reserva y aceptación | D3, D1 | B reserva el objeto de A; A acepta | Estados coherentes en ambos | PENDIENTE | PENDIENTE |
| 3 | Chat, reinicio y reconexión | D1, D3 | Mensajes A↔B; cerrar y reabrir la app; modo avión y volver | Sin duplicados; no leídos correctos; sin cierre | PENDIENTE | PENDIENTE |
| 4 | Entrega, devolución y calificación | D1, D3 | QR de entrega y devolución; ambos califican | Calificación visible en el perfil del otro | PENDIENTE | PENDIENTE |
| 5 | Incidencia | D3 | B abre una incidencia sobre la reserva | 201; visible en «mis incidencias» | PENDIENTE | PENDIENTE |
| 6 | Perfil con campos null, ausentes y presentes | D1–D4 | Perfiles con `phone` presente, ausente y `null`; `ratingAverage` `null` y numérico | Vacío o valor, sin cierre | PENDIENTE | PENDIENTE |
| 7 | Reserva con campos null, ausentes y presentes | D3, D4 | Reservas con `meetingPoint`, `delivery`, `return` y `cancelReason` en `null`, ausentes y presentes | Sin cierre; textos por defecto | PENDIENTE | PENDIENTE |
| 8 | Baja bloqueada | D1 | A con reserva activa intenta darse de baja | 409 con mensaje claro; la sesión sigue | PENDIENTE | PENDIENTE |
| 9 | Baja exitosa | D1 | A sin reservas activas se da de baja | 204; vuelve al inicio sin cierre | PENDIENTE | PENDIENTE |
| 10 | Revocación en el segundo dispositivo | D2 | Tras el caso 9, D2 usa la app | 401 en ≤60 s; vuelve al login sin cierre | PENDIENTE | PENDIENTE |
| 11 | Vista de la contraparte | D3, D4 | B y C abren reservas, chat, calificaciones e incidencias con A | «Cuenta eliminada»; chat cerrado (409); foto ausente tolerada; 0 cierres; 0 5xx | PENDIENTE | PENDIENTE |
| 12 | Logout | D3 | B cierra sesión y reintenta una acción | Pide login; refresh rechazado | PENDIENTE | PENDIENTE |
| 13 | Almacenamiento de tokens | D1–D4 | Revisar dónde se guardan (Keystore/Keychain); la API no usa cookies | Tokens fuera de almacenamiento plano | PENDIENTE | PENDIENTE |
| 14 | SMTP (solo si se habilita en staging) | D1, D2 | Verificación de correo; recuperación de contraseña | Código recibido; sesiones previas revocadas tras el cambio | PENDIENTE (SMTP apagado) | PENDIENTE |
| 15 | IA (solo si se habilita) | D3 | Entrada normal en español con datos sintéticos; sin permiso; proveedor caído | Salida válida; 401/403 sin permiso; degradación controlada | PENDIENTE | PENDIENTE |

Criterio de aprobación: 0 cierres y 0 respuestas 5xx inesperadas en D1–D4 con ambas builds, y el caso 10 dentro de 60 s.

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
| Puntuación ≥91/100 | ✗ 61/100 (línea base) | ✗ 61/100 |
| 0 altas o críticas abiertas | ✗ 6 altas (§3.5); H7 cerrada en staging | ✗ 7 altas (H7 abierta en producción) |
| Pruebas obligatorias aprobadas | ✗ mutación intermitente en `reco/domain/model` (§2.1); null en la base: 0 y baja 204 tras corregir H7 (§5.5) | ✗ sin desplegar; 24 null |
| 0 cierres ni 5xx en 4 dispositivos | ✗ PENDIENTE (§6) | ✗ PENDIENTE |
| **Decisión** | **NO-GO** | **NO-GO** |

Evidencias que faltan para reconsiderar: (1) puerta de mutación estable y en verde sobre el SHA a liberar; (2) `verify-no-nulls` = 0 en cada entorno tras una migración aprobada; (3) resultados de los 15 casos en D1–D4 con builds actual y candidata; (4) ZAP isolated sobre el SHA a liberar; (5) cierre de H1–H6 con su prueba de cierre; (6) ≥91/100 recalculado con evidencia.

## 11. Checklist para aplicar la migración en staging

Estado de la preparación (todo lo marcado se hizo **solo con lectura** o en la copia aislada):

- [x] Respaldo exacto identificado: `vaiven_staging_20261128T192302Z.archive.gz.enc`.
- [x] SHA-256 registrado al generarlo (`27f6388…53e9de`) y verificado contra la copia en Cloudinary.
- [x] Conteos actuales de staging = manifiesto (19/19 colecciones).
- [x] Restauración aislada de ese respaldo: 0 diferencias de conteo.
- [x] Migración probada en la copia aislada: `verify-no-nulls` 542 → 0, segunda pasada sin cambios, 0 diferencias de contrato HTTP.
- [x] Dry-run en staging: 276 documentos y 542 campos; 0 rutas sin soporte; 51 índices correctos.
- [x] Reversión documentada (§5.4).
- [x] Decisión explícita para aplicar en staging: **aprobada y ejecutada** (§5.5).
- [ ] Producción: fuera de alcance; no se prepara ni se aplica nada.
- [x] `enforce-validators` en staging: aprobado y aplicado para corregir H7 (§5.5).

Procedimiento propuesto si se aprueba (cada paso por `devops-mcp`, en `vaiven1-vm`):

1. Respaldo nuevo inmediatamente antes: `scripts/backup.sh staging --offsite`; anotar su SHA-256 y conteos.
2. Dry-run otra vez y comparar con §5.3 (si cambia, detenerse).
3. `admin migrate-remove-nulls --apply --backup-ref <public_id del paso 1>`.
4. `admin verify-no-nulls` = 0 (exit 0) y segunda pasada de dry-run = 0 cambios.
5. Smoke HTTPS (`scripts/smoke.sh`) y comparación de 21 respuestas HTTP con las de §5.2; 0 diferencias de contrato.
6. Si algo falla: detenerse y pedir autorización para restaurar el respaldo del paso 1 (§5.4).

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
