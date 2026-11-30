# Changelog

Todos los cambios relevantes de la API de VAIVÉN se documentan aquí.

El formato sigue [Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/) y el versionado sigue [Versionado Semántico](https://semver.org/lang/es/) (política en `docs/devsecops.md`, sección «Versionado y publicaciones»). La versión de la API REST (`/api/v1`) es independiente: sigue en `v1` mientras los cambios sean compatibles.

Cómo publicar: añadir la sección `## [X.Y.Z] - AAAA-MM-DD` en este archivo, fusionarla en `main` y ejecutar el workflow *Release* (`.github/workflows/release.yml`) con esa versión. El workflow exige que la sección exista y usa su texto como notas de la publicación.

## [Unreleased]

### Añadido
- Versión semántica opcional en `GET /api/v1/meta` (campo `semver`, variable `APP_SEMVER`); el campo `version` conserva el commit.
- Workflows `release.yml` (tag anotado y GitHub Release desde `main`) y `provenance.yml` (atestación de procedencia SLSA de la imagen).
- Pruebas de seguridad internas (fuzzing, 401/403 por ruta, IDOR, ZAP autenticado) y pruebas de mutación del dominio de sanciones (SPEC-20).
- Envío de correo por SMTP para verificar el correo y recuperar contraseñas.

### Cambiado
- Tiempo de inactividad de las conexiones HTTP configurable.
- Baja de cuenta limpia y datos sin `null` en MongoDB (SPEC-21).
- Prueba de tiempos de login intercalada y sin intermitencia.

### Pendiente
- Cierre de las condiciones de la evaluación QA y DevSecOps del 2026-11-28 (decisión NO-GO) antes de la primera publicación.

## [1.0.0] - Propuesta

Primera publicación en producción en la cuenta nueva de Azure (2 VMs ARM con balanceador público). Fecha por fijar al publicar; se completa al fusionar en `main`. Resume el trabajo de las specs 001 a 021 ya entregado en `develop` y `main`.

### Añadido
- Infraestructura y base (specs 001 y 002): VM de Azure con Docker Compose, MongoDB con replica set, Redis, HTTPS con Let's Encrypt, API en Go con arquitectura limpia, configuración por entorno, logs estructurados, `/healthz`, `/readyz` y `/api/v1/meta`, Dockerfile distroless y contrato OpenAPI 3.
- Cuentas y sesiones (spec 003): registro, inicio de sesión con JWT, perfil, baja de cuenta, contraseñas con argon2id y comando `create-admin`.
- Imágenes con Cloudinary (spec 004): firma de subida y resolución de URLs.
- Catálogo de objetos (spec 005) y búsqueda (spec 006).
- Solicitudes, precios y reservas (spec 007).
- Funciones sociales y de confianza (specs 008 a 011): mensajería, notificaciones, entrega y pagos, incidencias y sanciones, y remediación de seguridad SEC-001 a SEC-007.
- Operación (specs 012 y 013): comando `indexes` y fuente única de índices, `seed` idempotente, escenario de carga k6, stack propio de producción, rotación de registros, respaldos y despliegue sin SSH.
- IA generativa (spec 014): sugerencias de título y categoría a partir de una foto y asistente de proyectos, detrás de interruptores.
- Recomendaciones (spec 015): modelo híbrido «Recomendado para ti» con evaluación y datos sintéticos, detrás de `RECO_ENABLED`.
- Calidad (spec 016): auditoría, validación en la frontera y pruebas de contrato contra el OpenAPI.
- Despliegue continuo a staging (spec 017): CI, imagen en GHCR, OIDC y Run Command, pruebas de humo, carga y mutación.
- Seguridad reforzada (spec 018): cabeceras de seguridad, JWT con `iss`/`aud` y revocación, compresión, imagen firmada (Sigstore) con SBOM, alertas, pasarela mTLS y migración a dos VMs con balanceador.

### Cambiado
- Migración de la producción a la cuenta nueva de Azure: VMs ARM, imagen arm64 y sincronización VM1 a VM2.

### Seguridad
- Remediaciones SEC-001 a SEC-007, rol de administración validado contra la base, escáner de historial por firma, señuelo del login y límite de tasa por Redis.
- Cadena de suministro: acciones fijadas por SHA, imagen identificada por digest, firma verificada antes de desplegar.

## Historial previo a la primera publicación

Resumen por spec reconstruido de los pull requests fusionados (números entre paréntesis). Estas versiones no tienen tag; se listan solo como referencia.

- 2026-11-03 · Spec 001 — Azure y servicios: VM, NSG, bootstrap, TLS y MCP (#7 a #15, #17, #21, #23).
- 2026-11-05 a 2026-11-08 · Spec 002 — Base de la API: módulo Go, configuración, MongoDB, logger, errores, Dockerfile y calidad (#18, #22, #24 a #31, #34 a #41, #51).
- 2026-11-07 a 2026-11-08 · Spec 003 — Usuarios y sesiones (#42 a #44, #47).
- 2026-11-08 · Spec 004 — Imágenes con Cloudinary (#46).
- 2026-11-08 · Spec 005 — Objetos (#50).
- 2026-11-09 · Specs 006 a 010 — Búsqueda, solicitudes y reservas, mensajería, entrega y pagos (#53, #55 a #60).
- 2026-11-09 a 2026-11-10 · Specs 011 — Sanciones y remediación de seguridad (#61, #63).
- 2026-11-11 a 2026-11-12 · Specs 012 y 013 — Operación y producción (#70 a #81, #83, #84).
- 2026-11-17 · Release a producción de las specs 002 a 013 (#82).
- 2026-11-17 a 2026-11-18 · Specs 014 y 015 — IA generativa y recomendaciones (#85 a #102).
- 2026-11-18 · Spec 016 — Auditoría de calidad (#104, #105).
- 2026-11-08 a 2026-11-18 · Spec 017 — Despliegue continuo, humo, carga y mutación (#45, #48, #49, #52, #54, #106).
- 2026-11-18 a 2026-11-28 · Spec 018 — Hardening de seguridad y migración a dos VMs (#103, #107, #112, #115 a #117, #131, #133, #134).
- 2026-11-26 · Release a producción de las specs 014 a 018 (#126).
- 2026-11-27 a 2026-11-29 · Specs 020 y 021 — Pentest interno y baja de cuenta limpia (#128, #129, #138 a #143).
- 2026-11-28 · Release con la migración a la cuenta nueva de Azure (#135, #137).

[Unreleased]: https://github.com/VaivenEnterprise/VaivenApplication-Backend/compare/v1.0.0...develop
[1.0.0]: https://github.com/VaivenEnterprise/VaivenApplication-Backend/releases/tag/v1.0.0
