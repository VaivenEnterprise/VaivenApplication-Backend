# Evaluación QA y DevSecOps — respuestas a las 34 preguntas (corte 2026-12-02)

Respuestas al cuestionario de evaluación del backend, con evidencia verificable. Reemplaza a [`evaluacion-qa-devsecops-2026-11-28.md`](evaluacion-qa-devsecops-2026-11-28.md), que queda como línea base histórica.

| Elemento | Valor | Cómo se comprobó |
|---|---|---|
| Backend `develop` | `eeb0cfc` (merge del PR #196) | `git rev-parse origin/develop` |
| Backend `main` | `9366331` (merge del PR #192) | `git rev-parse origin/main` |
| Staging | `https://vaiven-api.westus2.cloudapp.azure.com:8443` → `version=eeb0cfc` | `GET /api/v1/meta` en vivo |
| Producción | `https://vaiven-api.westus2.cloudapp.azure.com` → `version=390970e` | `GET /api/v1/meta` en vivo |
| Historial de Git | Reescrito el 2026-12-01 (se quitó `Claude outputs/`): los SHA anteriores a esa fecha ya no existen | [`runbook-limpieza-historial.md`](../seguridad/runbook-limpieza-historial.md) |

> **Aviso sobre análisis automáticos.** Un análisis hecho sobre una copia local anterior al 2026-12-01 (por ejemplo, la rama `docs/SPEC-19-Fase-0`) describe el estado viejo: 1 VM, sin balanceador, 69 operaciones, compresión apagada, URL `vaiven-staging…`. Esos datos ya no son vigentes. Las cifras de esta página salen de `origin/develop` tras la reescritura y de comprobaciones en vivo.

## Respuestas

| # | Pregunta | Respuesta | Evidencia |
|---|---|---|---|
| 1 | ¿Nombre de la nube? | **Microsoft Azure**, región westus2, grupo `rg-vaiven-ha` (suscripción nueva de 2026-11-28) | `infra/ha.bicep` |
| 2 | ¿Se despliega en la nube? | **Sí.** Staging y producción corren en 2 VMs detrás de un balanceador; ambos responden en vivo | `GET /api/v1/meta` |
| 3 | ¿Servicios externos fuera de la nube principal? | **Sí:** Cloudinary (imágenes y CDN), Brevo (correo SMTP), Groq (IA compatible con OpenAI), Expo Push (notificaciones), GitHub y GHCR (código, CI/CD, imágenes), Let's Encrypt (certificados), Better Stack (monitoreo externo). Azure AI Content Safety (moderación de imágenes, spec 025) sí está dentro de Azure | `.env.example`, `internal/*/adapter`, `infra/terraform/observability` |
| 4 | % de seguridad DevSecOps | **84/100** (línea base 61/100 el 2026-11-28). Llega a **85/100**, el máximo con costo cero, al encender MFA obligatorio para administradores y Push protection | Rúbrica de la evaluación del 2026-11-28 más los controles aplicados después (tabla de abajo) |
| 5 | Controles implementados y faltantes (OWASP) | **SAST:** CodeQL, Semgrep con reglas propias, golangci-lint con gosec, fuzz (12). **DAST:** ZAP activo autenticado (usuario y admin) y ZAP pasivo tras cada despliegue de staging. **Secretos:** gitleaks en CI e historial, Azure Key Vault en staging y producción, historial limpio. **Validación de entradas:** decodificación JSON estricta, `validator`, límite de cuerpo, validadores `$jsonSchema` estrictos en MongoDB, moderación de imágenes y textos. **Otros:** JWT ES256 con `kid` y rotación, MFA TOTP, Argon2id, revocación en Redis, bitácora de auditoría encadenada, TLS interno (Mongo y Redis), cifrado del teléfono con AES-256-GCM, HSTS de 1 año. **Faltan:** MFA obligatorio para administradores (código listo, falta enrolar al segundo admin), Push protection de GitHub, WAF y pentest externo (con costo) | `.github/workflows/*`, `docs/seguridad/*` |
| 6 | ¿Nivel bancario o fintech? | **No.** Es un nivel sólido de startup. No se justifica el nivel bancario porque la app no maneja tarjetas, dinero ni efectivo, y no hay presupuesto para HSM, WAF, SIEM de pago ni pentest externo | — |
| 7 | ¿Vulnerabilidades críticas? | **0 críticas.** Riesgos residuales: MFA de administradores aún opcional; base de datos en un solo nodo (VM1, riesgo aceptado por costo); limpieza de caché pendiente en GitHub Support (caso abierto) | `riesgos-aceptados.md` |
| 8 | Herramientas DevSecOps en CI | CodeQL, Semgrep, golangci-lint con gosec, govulncheck, gitleaks, escaneo de comprimidos, Trivy (repositorio, imagen e IaC), SBOM CycloneDX, PSRule y lint de Bicep, validación de Terraform, contrato OpenAPI, política de ramas (`policy.mjs`), fuzz nocturno, mutación (gremlins), ZAP aislado, Dependabot. 14 workflows | `ci.yml`, `iac.yml`, `fuzz-nightly.yml`, `mutation.yml`, `zap*.yml` |
| 9 | Herramientas DevSecOps en CD | Imagen por digest, Trivy, SBOM, cosign (firma, atestación y verificación también en producción), procedencia SLSA, OIDC hacia Azure con rol mínimo, secretos desde Key Vault, smoke HTTPS, rollback, ZAP posterior al despliegue y aprobación obligatoria de otra persona para producción | `deploy-staging.yml`, `deploy-production.yml`, `provenance.yml` |
| 10 | ¿Cuántos endpoints? ¿Sin spec? | **79 operaciones**, contrato `0.13.0`. **0 sin spec**: todas trazan a una spec (las dos nuevas, `GET /auth/email-verification/link` y `POST /auth/email-verification/resend`, a la spec 026) | `api/openapi.yaml`, `TestEveryOperationIsClassified` |
| 11 | ¿Agentes de IA? | **11:** 4 nativos de OpenCode (plan, build, explore, general) y 7 propios (spec-writer, dev-go, modelador-mongo, qa-go, gestor-repo, devops-mcp, revisor-constitucion) | `AGENTS.md`, `.opencode/agents/` |
| 12 | ¿Skills? | **5:** sdd-workflow, go-clean-architecture, mongodb-go-patterns, api-rest-conventions, mcp-deploy | `.opencode/skills/` |
| 13 | ¿Memoria.md? | **Sí**, `memoria.md` (407 líneas) con decisiones, estado y aprendizajes por spec | `memoria.md` |
| 14 | Pruebas unitarias | **Sí: 1 185** funciones (1 417 en total menos las de integración), en verde en CI | `*_test.go` sin `//go:build integration` |
| 15 | Pruebas de seguridad | **Sí: ~141** funciones Go de seguridad por nombre (IDOR, autorización, manipulación de JWT, ES256, MFA, límite de tasa, revocación, PII), más 576 casos de 401 sobre todas las rutas protegidas, 26 pruebas Node de controles, ZAP (usuario y admin), 12 fuzz y mutación | `cmd/api/routes_security_test.go`, `*idor_integration_test.go`, `tests/security-*.mjs` |
| 16 | Pruebas de integración | **Sí: 232** funciones en 90 archivos, con MongoDB y Redis reales (testcontainers) | etiqueta `integration` |
| 17 | Endpoints sin algún tipo de prueba | **Unitaria: 0. Integración: 0.** Seguridad: solo las públicas por diseño (`/healthz`, `/readyz`, `/meta`, `GET /categories` y los enlaces públicos de verificación de correo), que se clasifican como públicas y se prueban como tales | Búsqueda de cada ruta en las pruebas; `routes_security_test.go` |
| 18 | Otras pruebas | Carga con k6 (estrés y soak), smoke diario, fuzz (12), benchmarks (5), mutación, contrato OpenAPI, arquitectura, chat de extremo a extremo, balanceador (`tests/lb`), Key Vault (`tests/kv`), verificadores de IaC, simulacros de alertas (caída de API y ráfaga de autenticación, ambos con correo recibido) | `load.yml`, `smoke.yml`, `tests/` |
| 19 | Instancias del backend | **2 VMs** ARM (`vaiven1-vm`: datos y API; `vaiven2-vm`: API) con 2 réplicas de la API por entorno (4 contenedores entre staging y producción) | `az vm list` |
| 20 | ¿Dónde se aplica caché? | Respuestas del asistente de IA, sugerencias de IA y recomendaciones, por el puerto `cache.Cache` hacia Redis; `Cache-Control: no-store` en respuestas autenticadas; Cloudinary como CDN de imágenes | `internal/assistant`, `suggest`, `reco` |
| 21 | ¿Redis? | **Sí**, Redis 7 con TLS y ACL: caché, límite de tasa y revocación de tokens. No es fuente de verdad | `internal/platform/redis` |
| 22 | ¿Logout? | **Sí**, `POST /api/v1/auth/logout`: revoca la familia de refresh en MongoDB y la sesión de acceso en Redis; si Redis falla, niega el acceso (503) | `internal/auth/usecase/logout.go` |
| 23 | ¿MCP? | **4:** `azure`, `cloudinary-assets`, `cloudinary-config` (en `opencode.json`) y `github` (remoto, reservado a `gestor-repo`) | `opencode.json`, `AGENTS.md` |
| 24 | Bases de datos / ¿NoSQL? | **MongoDB 7** (documental) y **Redis 7** (clave-valor). **Ambas NoSQL** | `deploy/*/docker-compose.yml` |
| 25 | Optimización de las bases de datos | Más de 50 índices (51 verificados con `admin indexes` el 2026-11-28; únicos, TTL, parciales, compuestos, `2dsphere`, texto), proyecciones, paginación por cursor con límite, transacciones (snapshot y majority), validadores estrictos sin `null`, WiredTiger acotado; Redis con `maxmemory` y LRU | `internal/adapter/mongo/indexes.go` |
| 26 | ¿Load Balancer? | **Sí**, Azure Load Balancer Standard (capa 4) con sondeo HTTPS | `infra/modules/ha-load-balancer.bicep` |
| 27 | ¿IaC? | **Bicep** (red, VMs, balanceador, Key Vault, Log Analytics, alertas, Defender) y **Terraform** (Better Stack: 4 monitores y un latido) | `infra/` |
| 28 | ¿SSL/TLS? | **Sí.** Let's Encrypt, TLS 1.2 o superior, HTTPS forzoso, HSTS de 1 año en producción (`max-age=31536000; includeSubDomains`) y TLS interno hacia MongoDB y Redis | `curl -I` en vivo |
| 29 | ¿Monolito o microservicios? | **Monolito modular con API REST**: módulos con Clean Architecture y 3 binarios (`api`, `admin`, `tlstunnel`) | `cmd/api/modules.go` |
| 30 | ¿CDN de imágenes? | **Sí, Cloudinary**, con subida firmada por propósito (objetos y foto de perfil) y borrado al eliminar | `internal/images/adapter/cloudinary` |
| 31 | ¿Observabilidad en la nube? | **Sí:** Azure Log Analytics con agente AMA, alertas por correo (API caída, VM no disponible, 5xx, ráfaga de autenticación, lentitud), workbook, trazas y métricas con OpenTelemetry (spec 027) y Defender gratuito. Además Better Stack en staging y producción | `ha-observability.bicep`, `specs/027-observabilidad-gratuita` |
| 32 | ¿JWT con Redis? | **Sí**, para la revocación inmediata de access tokens (por `jti`, usuario y sesión). Los refresh viven en MongoDB como hash. Los access se firman con ES256 y `kid` | `internal/platform/redis/revocation.go` |
| 33 | Caching / Rate limiting / Middleware / Pagination / Indexing / JSON serializers / Payload compression | **Sí / Sí / Sí** (ClientIP, SecurityHeaders, RequestID, Logging, Recover, CORS, Compress, RateLimit, límite de cuerpo) **/ Sí** (cursor) **/ Sí** (más de 50 índices) **/ Sí** (`encoding/json` con DTO) **/ Sí**, gzip **encendido por omisión** | `internal/adapter/http/router.go`, `internal/config/edge.go` |
| 34 | ¿Versionamiento? | **Sí:** `/api/v1`, contrato `0.13.0`, versión de commit en `/meta`, `CHANGELOG.md` y `release.yml` para tags semver | `handler/meta.go`, `release.yml` |

## Controles aplicados desde la línea base (61 → 84)

| Control | Dónde está activo |
|---|---|
| 2 VMs con balanceador | Staging y producción |
| TLS interno MongoDB y Redis (con ACL) | Staging y producción |
| Azure Key Vault para secretos | Staging y producción |
| Bitácora de auditoría encadenada (`audit_log`) | Staging y producción |
| Log Analytics, alertas por correo y Defender gratuito | Azure |
| Alerta de autenticación que sí se dispara (cuenta también los bloqueos por límite de tasa) | Azure, spec 027 |
| Trazas y métricas con OpenTelemetry | Spec 027 |
| Compresión gzip encendida | Staging y producción |
| JWT ES256 con `kid` (HS256 retirado) | Staging y producción |
| Cifrado del teléfono (AES-256-GCM) | Staging y producción |
| MFA TOTP disponible para todas las cuentas | Staging y producción |
| HSTS de 1 año | Producción |
| Correo transaccional (Brevo) y verificación de correo obligatoria | Staging y producción |
| Moderación de imágenes y textos | Spec 025 |
| Historial de Git sin secretos (filter-repo y caso en GitHub Support) | GitHub |
| Semgrep, PSRule, ZAP admin y posterior al despliegue, SLSA, cosign en producción | CI/CD |

## Pendientes para 85/100

1. Enrolar MFA del segundo administrador y encender `MFA_REQUIRED_FOR_ADMIN=true` en staging y producción.
2. Activar Secret scanning y Push protection en GitHub (cuenta dueña del repositorio).
3. Cierre del caso de GitHub Support (purga de caché y refs de PR).
