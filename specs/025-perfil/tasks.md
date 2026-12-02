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

- [ ] **T003** Dominio de la cuenta: `Avatar`, `Bio`, `ValidateBio`, `Public()`
  - Archivos: `internal/auth/domain/user.go`, `user_test.go`
  - Aceptación: reglas de RF-05 y C-2; cuenta dada de baja sin foto ni bio en `Public()`; cobertura ≥ 80 %
  - Refs: RF-05, RF-07

- [ ] **T004** Repositorio y esquema de `users`
  - Archivos: `internal/auth/adapter/mongo/{user_repo.go, schema.go}` y pruebas (unitarias e integración)
  - Aceptación: `$set`/`$unset` de `avatar` y `bio` sin `null`; `Deactivate` quita `avatar` y `bio`; `$jsonSchema` acepta los nuevos y rechaza `null`; teléfono sigue cifrado (pruebas de la 024 en verde)
  - Refs: RF-04, RF-08, RF-09, RNF-01 · CA-05, CA-08, CA-09

- [ ] **T005** Caso de uso `UpdateProfile` y baja
  - Archivos: `internal/auth/usecase/{profile.go, ports.go, service.go, deactivate.go}` y pruebas con fakes
  - Aceptación: flujo de plan §3.3; job `image` solo al reemplazar o quitar (no si es la misma foto); Resolve o Cloudinary fallan → nada cambia; bio moderada; baja encola la foto de perfil
  - Refs: RF-02 a RF-06, RF-08 · CA-02 a CA-06, CA-08

- [ ] **T006** HTTP de `PATCH /me`, `GET /me`, `GET /users/{id}` y composición
  - Archivos: `internal/auth/adapter/http/{dto.go, handler.go}` y pruebas, `cmd/api/main.go` (dependencias de `auth`)
  - Aceptación: ausente / `null` / valor para `avatar` y `bio`; respuestas con `avatar.url` y `thumbUrl` y `bio` omitidos si no hay; 401; mass assignment sigue en verde
  - Refs: RF-06, RF-07 · CA-02, CA-06, CA-07

- [ ] **T007** Integración y seguridad de punta a punta
  - Archivos: `internal/auth/adapter/http/profile_integration_test.go` (nuevo)
  - Aceptación: con MongoDB (testcontainers) y Cloudinary falso: poner, reemplazar (job), quitar, IDOR (foto ajena y de `item_photo`) → 400 sin cambios, 401, baja deja job y documento sin `avatar`/`bio`/`phone`, dos PATCH concurrentes no dejan huérfana sin job
  - Refs: RNF-02, RNF-03 · CA-03, CA-04, CA-07, CA-08

- [ ] **T008** Cierre: `memoria.md`, verificación y PR
  - Archivos: `memoria.md`, `specs/025-perfil/tasks.md`
  - Aceptación: `go vet`, `golangci-lint`, `go test -race ./...` e integración en verde; PR a `develop` con Resumen, Validación y Seguridad; staging se despliega solo al fusionar (Art. XIII.5)
