# Tareas 025 — Foto de perfil y edición del perfil (backend)

- **Dueño sugerido:** BE-A · **Estado:** aprobada el 2026-12-01 · `[P]` = paralelizable
- Una tarea a la vez. Cada tarea con código termina con `gofmt`, `go vet`, `golangci-lint` y las pruebas del paquete en verde, y se marca `[x]` aquí.
- Rama única de la fase: `feat/SPEC-25-Fase-1` → PR a `develop`.

## Fase 1 — Foto de perfil, biografía y baja

- [x] **T001** Contrato (Art. IV.6, XII.2)
  - Archivos: `api/openapi.yaml`, `api/paths/{auth,uploads,users}.yaml`, `internal/adapter/http/docs/openapi.yaml` (bundle)
  - Aceptación: cambios de plan §2; `make lint-api` sin errores; bundle regenerado; solo campos opcionales nuevos (compatible)
  - Refs: RF-01, RF-02, RF-04 a RF-07 · CA-10

- [x] **T002** Imágenes: propósito `avatar`
  - Archivos: `internal/images/domain/image.go`, `internal/images/adapter/http/handler.go` y sus pruebas
  - Aceptación: firma con `avatar` → carpeta `…/avatar/<userId>/`, `type: upload`; `OwnedBy` rechaza otra persona y otro propósito; el resto de propósitos sin cambio
  - Refs: RF-01 · CA-01, CA-03

- [x] **T003** Dominio de la cuenta: `Avatar`, `Bio`, `ValidateBio`, `Public()`
  - Archivos: `internal/auth/domain/user.go`, `user_test.go`
  - Aceptación: reglas de RF-05 y C-2; cuenta dada de baja sin foto ni bio en `Public()`; cobertura ≥ 80 %
  - Refs: RF-05, RF-07

- [x] **T004** Repositorio y esquema de `users`
  - Archivos: `internal/auth/adapter/mongo/{user_repo.go, schema.go}` y pruebas (unitarias e integración)
  - Aceptación: `$set`/`$unset` de `avatar` y `bio` sin `null`; `Deactivate` quita `avatar` y `bio`; `$jsonSchema` acepta los nuevos y rechaza `null`; teléfono sigue cifrado (pruebas de la 024 en verde)
  - Refs: RF-04, RF-08, RF-09, RNF-01 · CA-05, CA-08, CA-09

- [x] **T005** Caso de uso `UpdateProfile` y baja
  - Archivos: `internal/auth/usecase/{profile.go, ports.go, service.go, deactivate.go}` y pruebas con fakes
  - Aceptación: flujo de plan §3.3; job `image` solo al reemplazar o quitar (no si es la misma foto); Resolve o Cloudinary fallan → nada cambia; bio moderada; baja encola la foto de perfil
  - Refs: RF-02 a RF-06, RF-08 · CA-02 a CA-06, CA-08

- [x] **T006** HTTP de `PATCH /me`, `GET /me`, `GET /users/{id}` y composición
  - Archivos: `internal/auth/adapter/http/{dto.go, handler.go}` y pruebas, `cmd/api/main.go` (dependencias de `auth`)
  - Aceptación: ausente / `null` / valor para `avatar` y `bio`; respuestas con `avatar.url` y `thumbUrl` y `bio` omitidos si no hay; 401; mass assignment sigue en verde
  - Refs: RF-06, RF-07 · CA-02, CA-06, CA-07

- [x] **T007** Integración y seguridad de punta a punta
  - Archivos: `internal/auth/adapter/http/profile_integration_test.go` (nuevo)
  - Aceptación: con MongoDB (testcontainers) y Cloudinary falso: poner, reemplazar (job), quitar, IDOR (foto ajena y de `item_photo`) → 400 sin cambios, 401, baja deja job y documento sin `avatar`/`bio`/`phone`, dos PATCH concurrentes no dejan huérfana sin job
  - Refs: RNF-02, RNF-03 · CA-03, CA-04, CA-07, CA-08

- [x] **T008** Cierre: `memoria.md`, verificación y PR
  - Archivos: `memoria.md`, `specs/025-perfil/tasks.md`
  - Aceptación: `go vet`, `golangci-lint`, `go test -race ./...` e integración en verde; PR a `develop` con Resumen, Validación y Seguridad; staging se despliega solo al fusionar (Art. XIII.5)

## Fase 2 — Contenido sensible (aprobada el 2026-12-01)

- [x] **T009** Spec, plan, tareas y contrato de la fase 2
  - Archivos: `specs/025-perfil/*`, `api/openapi.yaml` y `api/paths/{items,uploads,auth}.yaml` (descripción del 400 y del 503), bundle
  - Aceptación: RF-20 a RF-29 escritos; `make lint-api` sin errores

- [x] **T010** Filtro de groserías y lenguaje denigrante
  - Archivos: `internal/moderation/{blocklist.go, filter.go}` y pruebas
  - Aceptación: CA-24 y CA-25; las pruebas existentes del filtro siguen en verde

- [x] **T011** `displayName` moderado en registro y `PATCH /me`
  - Archivos: `internal/auth/usecase/{register.go, profile.go}` y pruebas
  - Aceptación: un nombre con una grosería da 400 en `displayName`

- [x] **T012** Adaptador de Azure AI Content Safety
  - Archivos: `internal/images/adapter/contentsafety/*`, `internal/images/adapter/cloudinary/urlbuilder.go` y pruebas
  - Aceptación: plan F2-A; sin SDK; pruebas con `httptest`; la llave nunca aparece en errores

- [x] **T013** Escaneo en `Resolve`, configuración y composición
  - Archivos: `internal/images/{service.go, usecase/*}`, `internal/config/*`, `cmd/api/main.go`, `.env.example` y pruebas
  - Aceptación: CA-20 a CA-23

- [x] **T014** Integración, verificación y PR
  - Archivos: pruebas de integración, `memoria.md`, este archivo
  - Aceptación: `go vet`, `golangci-lint`, `-race` e integración en verde; PR con Resumen, Validación y Seguridad

- [ ] **T015** Despliegue de Content Safety en staging (`devops-mcp`, con aprobación)
  - Aceptación: recurso F0 creado, variables cargadas y una foto de prueba marcada rechazada en staging
  - Avance (2026-12-01): recurso `vaiven-cs-nyvp` (ContentSafety, F0, westus2, `rg-vaiven-ha`) creado tras registrar el proveedor `Microsoft.CognitiveServices`; probado contra la API real (200). Secretos `staging-CONTENT-SAFETY-ENDPOINT` y `staging-CONTENT-SAFETY-KEY` en Key Vault (rol Secrets Officer temporal, retirado al terminar). Falta: desplegar staging con los PR #189 y #193 fusionados y comprobar el rechazo de una foto de prueba. Producción sin secretos.

