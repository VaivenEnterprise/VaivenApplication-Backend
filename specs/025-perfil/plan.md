# Plan 025 — Foto de perfil y edición del perfil (backend)

- **Spec:** `spec.md` · **Estado:** aprobada el 2026-12-01 · **Constitución:** v2.0.0
- **Sin dependencias nuevas** (Art. VIII): driver oficial de MongoDB v2, `validator/v10`, `slog` y biblioteca estándar.

## 1. Enfoque

Se reutiliza todo lo que ya existe; no se crea un módulo nuevo:

1. **Imágenes (spec 004):** un propósito más, `avatar`, público. `Resolve` y `OwnedBy` ya garantizan carpeta de la persona y del propósito (anti-IDOR).
2. **Cuenta (spec 003, módulo `auth`):** `PATCH /me` crece con `avatar` y `bio`. El caso de uso resuelve la imagen **antes** de la transacción (llamada de red a Cloudinary fuera de ella) y dentro de la transacción lee el avatar actual, actualiza y encola el borrado del anterior.
3. **Bandeja de salida (spec 021):** el borrado de la foto anterior y el de la baja son jobs `image` de `deletion_jobs`; el worker existente los ejecuta con reintento (no se necesita worker nuevo).

## 2. Contrato (Art. IV.6) — primera tarea

| Archivo | Cambio |
|---|---|
| `api/openapi.yaml` | `ImagePurpose` += `avatar`; `UpdateMeRequest` += `avatar` (`ImageInput` o `null`) y `bio` (`string` 0–160 o `null`); `User` y `PublicUser` += `avatar` (`Image`, opcional) y `bio` (opcional) |
| `api/paths/auth.yaml` | Descripción y ejemplos de `PATCH /me` (poner, reemplazar, quitar; 400 por foto ajena; 503) |
| `api/paths/uploads.yaml` | Descripción: `avatar` → `type: upload`, carpeta propia |
| `api/paths/users.yaml` | Ejemplo con `avatar` y `bio` |
| `internal/adapter/http/docs/openapi.yaml` | `make docs-bundle` |

Cambio **compatible**: solo campos opcionales nuevos y un valor de enum nuevo en una petición.

## 3. Diseño por capa

### 3.1 `internal/images`
- `domain.PurposeAvatar = "avatar"`; `Valid()` lo acepta; `Delivery()` → `public`.
- `adapter/http/handler.go`: `oneof=item_photo evidence avatar`; mensaje de `ErrInvalidPurpose` actualizado.

### 3.2 `internal/auth/domain`
- `User` += `Avatar *images.Image` (tipo de `internal/images/domain`, que solo usa biblioteca estándar: no rompe Art. III) y `Bio *string`.
- `PublicUser` += `Avatar`, `Bio`; `Public()` los omite si la cuenta no está activa.
- `NormalizeBio`, `ValidateBio` (1–160 runas, sin caracteres de control salvo `\n`, máx. 2 saltos — C-2).

### 3.3 `internal/auth/usecase`
- `ProfileChanges` += `Avatar *images.Ref`, `ClearAvatar bool`, `Bio *string`, `ClearBio bool`.
- `Deps` += `Images imgport.Service` (nil = `avatar` responde 503 con mensaje claro) y `Moderation moderation.Checker` (nil = `AllowAll`).
- `UpdateProfile`:
  1. Valida campos (incluye «al menos uno»).
  2. Si `bio`: `Moderation.Check`; rechazado → 400 `bio`.
  3. Si `avatar`: `Images.Resolve(ctx, userID, PurposeAvatar, "avatar", [ref])` → `images.Image` verificada. Fuera de la transacción.
  4. `Tx.Do`: `Users.ByID` (avatar actual) → si el `publicId` es el mismo, se descarta el cambio de avatar → `Users.UpdateProfile` → si cambió o se quitó y había uno, `Jobs.Enqueue(JobImage{PublicID viejo, Delivery "upload"})`.
- `eraseInTx` (baja): si `current.Avatar != nil`, agrega un job `image` a los de los erasers.
- Puerto `Users.UpdateProfile` sin cambio de firma (los campos nuevos viajan en `ProfileChanges`); el avatar verificado viaja en un campo `AvatarImage *images.Image` de `ProfileChanges` que llena el caso de uso.

### 3.4 `internal/auth/adapter/mongo`
- `userDoc` += `Avatar *avatarDoc \`bson:"avatar,omitempty"\`` y `Bio *string \`bson:"bio,omitempty"\``.
- `UpdateProfile`: `$set avatar`/`bio`, `$unset` al quitarlos; combina `$unset` con el de `phone`.
- `Deactivate`: `$unset` += `avatar`, `bio`.
- `schema.go`: propiedades `avatar` (objeto con `publicId` string ≤ 255, `delivery` enum, enteros) y `bio` (string, `maxLength` 160·4 bytes). Se aplica con `collMod` al arrancar como hoy.

### 3.5 `internal/auth/adapter/http`
- `updateMeRequest` += `Avatar json.RawMessage`, `Bio json.RawMessage` (distinguen ausente / `null` / valor, como `phone`).
- `userResponse` / `publicUserResponse` += `Avatar *imageResponse \`json:"avatar,omitempty"\``, `Bio *string \`json:"bio,omitempty"\``. Las URL se calculan con `Images.URLs` (vía caso de uso o un `func` inyectado en el handler).

### 3.6 `cmd/api/main.go`
- Pasar `images.Service` y `moderation.Checker` (los mismos que reciben `items`) a `authusecase.Deps`. Una línea por dependencia; sin rutas nuevas.

## 4. Pruebas

| Tipo | Qué |
|---|---|
| Unitarias `images/domain` | `PurposeAvatar` válido, entrega pública, `OwnedBy` rechaza otra persona y otro propósito |
| Unitarias `auth/domain` | `ValidateBio`, `Public()` sin foto ni bio tras la baja |
| Unitarias `auth/usecase` (fakes) | poner/reemplazar/quitar/igual; job encolado solo cuando corresponde; Resolve falla → nada cambia; 503; bio moderada; baja encola el avatar |
| HTTP (`httptest`) | `null` vs ausente vs valor; 401; 400 por tipo; mass assignment sigue rechazando `email`/`role` |
| Integración (testcontainers) | `UpdateProfile` guarda y quita sin `null`; `$jsonSchema` acepta/rechaza; `Deactivate` quita `avatar`/`bio`; teléfono sigue cifrado; flujo HTTP completo con Cloudinary falso (`httptest` + `AdminOptions`) incluido IDOR |
| Seguridad | IDOR (foto ajena y de otro propósito), 401, cuerpo inválido, `publicId` > 255, logs sin datos |

`-race` en podman con `golang:1.26.11` (Windows sin gcc).

## 5. Riesgos

| Riesgo | Mitigación |
|---|---|
| Foto subida y nunca usada (huérfana en Cloudinary) | Igual que hoy con objetos; aceptado. Seguimiento posible: limpieza por carpeta |
| Borrado de la foto anterior falla | Job con reintento y arrendamiento (spec 021) |
| Conflicto de escritura concurrente | La transacción de MongoDB reintenta; prueba de integración con dos PATCH en paralelo |
| Documentos viejos sin `avatar`/`bio` | Campos opcionales; lectura tolera ausencia |
