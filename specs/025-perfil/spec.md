# Spec 025 — Foto de perfil y edición del perfil (backend)

- **Dueño sugerido:** BE-A (auth, spec 003; imágenes, spec 004). Es una sugerencia; el reparto lo confirma el responsable en `ROADMAP.md`.
- **Depende de:** 003 (cuenta), 004 (imágenes), 021 (baja limpia y bandeja de salida), 024 (teléfono cifrado) — todas desplegadas en staging.
- **Prioridad:** P2 · **Constitución:** v2.0.0 · **Estado:** **Aprobada** — aprobada por la persona responsable el 2026-12-01 (Art. I) · **Fecha:** 2026-12-01
- **Rama y PR:** `feat/SPEC-25-Fase-1` → `develop` (Art. XV). Sin despliegue a producción.

## 1. Objetivo y por qué

Hoy la persona solo puede cambiar su nombre y su teléfono (`PATCH /api/v1/me`). En una plataforma de préstamo entre personas, ver la cara (o una imagen) y unas líneas de quien presta o pide da confianza. Esta spec agrega:

1. **Foto de perfil** (avatar): subida firmada a Cloudinary en una carpeta propia, verificada antes de guardarla, con reemplazo y borrado de la foto anterior.
2. **Biografía corta** opcional, visible en el perfil público.
3. **Baja de cuenta completa para el perfil:** al darse de baja (spec 021) también se borra la foto de perfil en Cloudinary y se quitan del documento la foto, la biografía y el teléfono.

## 2. Estado actual (verificado en el código, `develop` = `9c458c2`)

| Tema | Hoy | Dónde |
|---|---|---|
| Editar perfil | `PATCH /me` con `displayName` (2–40) y `phone` (`null` lo borra con `$unset`). Al menos un campo | `internal/auth/usecase/profile.go`, `adapter/http/dto.go`, `UpdateMeRequest` |
| Teléfono | Se guarda **cifrado** (AES-256-GCM, `PII_ENCRYPTION_*`, spec 024) | `internal/auth/adapter/mongo/pii_phone.go` |
| Perfil público | `GET /users/{id}`: id, nombre, calificación y antigüedad; baja = «Cuenta eliminada» | `PublicUser`, `domain.User.Public()` |
| Firma de subida | `POST /uploads/signature` con `purpose` = `item_photo` (pública) o `evidence` (privada); carpeta `vaiven/<env>/<purpose>/<userId>/<id>`; `overwrite=false`; 30 firmas/h | `internal/images` |
| Verificar imagen | `images.Service.Resolve`: carpeta de la persona **y del propósito**, existe en Cloudinary, formato jpg/jpeg/png/webp, ≤ 5 MB | `internal/images/usecase/resolve.go` |
| Borrar imagen | Puerto `images/port.Destroyer` + bandeja de salida `deletion_jobs` (job `image`, reintento con arrendamiento). El worker reclama **todos** los jobs vencidos, no solo los de cuentas dadas de baja | `internal/auth/usecase/resume.go`, `adapter/mongo/deletion_jobs.go` |
| Baja | Transacción única; `Users.Deactivate` hace `$unset` de teléfono, MFA, etc.; las fotos de objetos se encolan como jobs `image` | `internal/auth/usecase/deactivate.go`, `user_repo.go` |
| Fotos de objetos al reemplazar | `PATCH /items/{id}` con `photos` reemplaza la lista pero **no** borra las anteriores en Cloudinary (quedan huérfanas) | `internal/items/usecase/update.go` — fuera de alcance, ver §9 |

## 3. Historias

| # | Prio. | Historia |
|---|---|---|
| H-01 | P1 | Como persona usuaria, quiero subir una foto de perfil para que quien me preste o me pida un objeto me reconozca. |
| H-02 | P1 | Como persona usuaria, quiero cambiar o quitar mi foto, y que la anterior no quede guardada en ningún lado. |
| H-03 | P2 | Como persona usuaria, quiero escribir una biografía corta que se vea en mi perfil público. |
| H-04 | P1 | Como persona usuaria, quiero que al darme de baja se borren mi foto y los datos de mi perfil. |
| H-05 | P1 | Como equipo, queremos que nadie pueda poner como su foto la imagen de otra persona ni una foto de objeto o evidencia. |

## 4. Requisitos funcionales

- **RF-01 Propósito `avatar`.** `POST /uploads/signature` acepta `purpose: avatar`. La imagen es **pública** (`type: upload`) y va a `vaiven/<env>/avatar/<userId>/<id>`, con las mismas reglas de firma (formatos, `overwrite=false`, un solo `publicId`) y el mismo límite de 30 firmas por hora.
- **RF-02 Poner o reemplazar la foto.** `PATCH /me` acepta `avatar: { "publicId": "…" }`. El servidor la verifica con `images.Service.Resolve` (propósito `avatar`, exactamente una imagen): debe estar en la carpeta `avatar` **de quien la envía**, existir en Cloudinary, ser jpg/jpeg/png/webp y pesar ≤ 5 MB. Si no cumple: `400 validation_failed` con detalle en `avatar.publicId`; si Cloudinary no responde: `503` y **nada cambia**.
- **RF-03 Borrar la foto anterior.** Si había otra foto, en la **misma transacción** que guarda la nueva se encola un job `image` en `deletion_jobs` para borrar la anterior en Cloudinary (reintento del worker de la spec 021). Si el `publicId` enviado es el mismo que la foto actual, no cambia nada ni se encola nada.
- **RF-04 Quitar la foto.** `avatar: null` quita la foto con `$unset` (nunca `null` en MongoDB) y encola su borrado.
- **RF-05 Biografía.** `PATCH /me` acepta `bio`: texto de 1 a 160 caracteres tras quitar espacios en los extremos; sin saltos de línea de más de 2 seguidos (C-2). `bio: null` o `""` la quita con `$unset`. Se revisa con `moderation.Checker` (como los textos de objetos); un texto rechazado da `400 validation_failed` en `bio` (C-1).
- **RF-06 Campos editables.** Exactamente: `displayName`, `phone`, `avatar`, `bio`. Cualquier otro campo (correo, rol, calificación, estado, MFA…) se ignora o se rechaza como hoy (prueba de asignación masiva existente). El correo **no** se edita aquí (spec 023). Un cuerpo sin ninguno de los cuatro: `400`.
- **RF-07 Respuestas.** `User` (GET/PATCH `/me`) y `PublicUser` (`GET /users/{id}`) agregan `avatar` (esquema `Image`, con `url` y `thumbUrl`) y `bio`, **ambos opcionales: se omiten** si no hay. Una cuenta dada de baja nunca muestra foto ni biografía.
- **RF-08 Baja.** Al darse de baja (spec 021), dentro de la misma transacción: se encola el borrado de la foto de perfil y `Users.Deactivate` hace `$unset` de `avatar` y `bio` (además de lo que ya quita, teléfono incluido). La verificación de la 021 (sin `null`, nada identificable) sigue pasando.
- **RF-09 Teléfono intacto.** El teléfono sigue cifrado con AES-256-GCM; cambiar foto o biografía no lo toca ni lo descifra de más.

## 5. Requisitos no funcionales

- **RNF-01 Sin `null` en MongoDB** (spec 021): `avatar` y `bio` llevan `omitempty`; quitar es `$unset`. El `$jsonSchema` de `users` acepta `avatar` (objeto `{publicId, width, height, format, bytes, delivery}`) y `bio` (cadena ≤ 160) y **no** `null`.
- **RNF-02 Seguridad (Art. VI):** 401 sin sesión; sin IDOR (no se acepta un `publicId` de otra persona ni de otro propósito, aunque exista en Cloudinary); validación de tamaño de cuerpo y de `publicId` (≤ 255); logs sin `publicId`, biografía ni teléfono.
- **RNF-03 Concurrencia:** dos `PATCH /me` con foto a la vez no dejan una foto huérfana sin job de borrado (la transacción de MongoDB aborta y reintenta ante conflicto de escritura).
- **RNF-04 Sin dependencias nuevas** (Art. VIII). Clean Architecture (Art. III): `auth/usecase` usa los puertos `images/port.Service` y `moderation.Checker`, sin importar Cloudinary ni Mongo.

## 6. Criterios de aceptación

| # | Criterio |
|---|---|
| CA-01 | Firma con `purpose: avatar` devuelve `publicId` bajo `vaiven/<env>/avatar/<miId>/` y `type: upload`. |
| CA-02 | `PATCH /me {avatar:{publicId: <mío, avatar>}}` → 200 con `avatar.url` y `thumbUrl`; el documento guarda la referencia sin `null`. |
| CA-03 | `publicId` de **otra persona** (o mío pero de `item_photo`/`evidence`) → 400 `avatar.publicId`, nada cambia y no se consulta Cloudinary. |
| CA-04 | Reemplazar la foto deja **un** job `image` con el `publicId` anterior; reenviar la misma foto no deja ninguno. |
| CA-05 | `avatar: null` quita el campo (`$unset`) y encola el borrado. |
| CA-06 | `bio` válida se guarda y aparece en `GET /users/{id}`; `bio` de 161 caracteres → 400; `bio: null` la quita. |
| CA-07 | Sin token → 401 en `PATCH /me` y en la firma. |
| CA-08 | La baja encola el borrado de la foto de perfil y deja el documento sin `avatar`, `bio` ni `phone`; `GET /users/{id}` muestra «Cuenta eliminada» sin foto. |
| CA-09 | Las pruebas de teléfono cifrado (spec 024) y de sin `null` (spec 021) siguen en verde. |
| CA-10 | `openapi.yaml` y su bundle (`internal/adapter/http/docs/openapi.yaml`) actualizados; `make lint-api` sin errores. |

## 7. Decisiones

- **C-1 (resuelta 2026-12-01):** la biografía entra en esta spec, hasta 160 caracteres y revisada con `moderation.Checker`.
- **C-2 (se aplica la propuesta; ajustable en revisión):** permitir hasta 3 líneas (máximo 2 saltos), sin caracteres de control.
- **C-3 (resuelta 2026-12-01: fase 2 aparte).** El puerto compartido `users.Directory` (lo usan objetos, reservas, chat y calificaciones) no lleva foto. Propuesta: **fuera de esta fase**; una fase 2 agregaría `avatar` a `users.PublicUser` y a las respuestas de esos módulos, coordinado con sus dueños (Art. XII).
- **C-4 (se aplica la propuesta; ajustable en revisión):** no hay revisión automática de imágenes (Cloudinary la cobra). Propuesta: sin moderación automática; las denuncias existentes (spec 011) cubren el abuso.

## 8. Fuera de alcance

- Recortar o redimensionar en el servidor (Cloudinary entrega `thumbUrl` con transformación).
- Cambiar el correo (spec 023) o la contraseña.
- Borrar las fotos huérfanas de objetos al reemplazarlas (§9).

## 9. Seguimientos detectados

- `PATCH /items/{id}` con `photos` no borra las fotos anteriores en Cloudinary; podría reutilizar el mismo patrón de RF-03. Se anota para el dueño de la spec 005.

---

## Fase 2 — Contenido sensible: imágenes y lenguaje ofensivo

- **Estado:** aprobada por la persona responsable el 2026-12-01 (eligió Azure AI Content Safety y pidió bloquear groserías y palabras denigrantes en objetos y mensajes).
- **Rama y PR:** `feat/SPEC-25-Fase-2`. Depende de la fase 1 (PR #189).

### F2-1. Por qué

La fase 1 dejó la decisión C-4 en «sin moderación automática de imágenes». Además, el filtro de texto de la spec 011 (`moderation.Filter`) solo bloquea contenido sexual, armas, drogas y actividades ilegales: no detecta groserías ni insultos denigrantes. La persona responsable pidió que nada de eso se pueda publicar. Esta fase reemplaza C-4.

### F2-2. Requisitos

- **RF-20 Imágenes sensibles.** Toda foto de objeto (`item_photo`) y de perfil (`avatar`) se revisa con **Azure AI Content Safety** (Analyze Image, `api-version=2024-09-01`) dentro de `images.Service.Resolve`, después de verificar dueño, formato y tamaño. Se envía una copia reducida que genera Cloudinary (máximo 1024 × 1024, JPEG): Azure acepta hasta 4 MB.
- **RF-21 Umbral.** Se rechaza si alguna categoría (Sexual, Violence, Hate o SelfHarm) llega a gravedad **4 o más** (escala 0, 2, 4, 6). El umbral se configura con `CONTENT_SAFETY_MIN_SEVERITY` (2, 4 o 6).
- **RF-22 Rechazo.** Una imagen rechazada da `400 validation_failed` con detalle «la imagen no cumple las reglas de contenido» en su campo. Se borra de Cloudinary (mejor esfuerzo) y no se guarda nada.
- **RF-23 Falla cerrada.** Si Content Safety no responde, devuelve error o se agota la cuota gratuita: `503 service_unavailable` y la imagen no se acepta.
- **RF-24 Alcance.** Las evidencias (`evidence`, privadas) **no** se revisan: una foto de un daño puede marcarse sin serlo. Las imágenes ya guardadas no se revisan hacia atrás.
- **RF-25 Activación.** La revisión se activa cuando hay `CONTENT_SAFETY_ENDPOINT` y `CONTENT_SAFETY_KEY`. Sin ellas queda apagada y la API avisa en el log al arrancar en staging o producción. El recurso de Azure (nivel F0, 5 000 imágenes al mes sin cobro) lo crea `devops-mcp` con aprobación humana (Art. XIII).
- **RF-26 Groserías y lenguaje denigrante.** `moderation.Filter` agrega dos categorías: **lenguaje ofensivo** (groserías e insultos de uso común en México) y **lenguaje discriminatorio** (insultos por orientación, género, origen o discapacidad). Aplica en todos los lugares que ya usan el filtro: título, descripción y reglas de objetos, mensajes del chat, biografía, asistente y sugerencias de IA.
- **RF-27 Evasión básica.** En esas dos categorías se detectan las variantes comunes: letras repetidas («pendejooo»), números o símbolos por letras («p3nd3jo») y letras separadas por espacios o signos («p.e.n.d.e.j.o»).
- **RF-28 Sin falsos positivos obvios.** No se bloquean palabras con un uso legítimo frecuente en objetos («pinche de cocina», «perra» o «zorra» como animales, «pito» como silbato). Esas palabras quedan fuera de la lista o como excepción.
- **RF-29 Nombre visible.** `displayName` (registro y `PATCH /me`) también pasa por el filtro de texto, porque es público.

### F2-3. Seguridad

- La llave de Content Safety es un secreto (`config.Secret`): nunca en logs ni respuestas; va en el entorno o en Key Vault (spec 024).
- El adaptador solo descarga imágenes de `https://res.cloudinary.com/<cloud>/` (sin SSRF) y solo envía datos al endpoint configurado `https://*.cognitiveservices.azure.com`. Lee como máximo 4 MB y tiene tiempo de espera.
- Los logs no incluyen la imagen, el `publicId` ni el texto rechazado; solo la categoría.

### F2-4. Criterios de aceptación

| # | Criterio |
|---|---|
| CA-20 | Una foto de objeto o de perfil marcada con gravedad ≥ 4 da 400, se borra de Cloudinary y no se guarda. |
| CA-21 | Con Content Safety caído o con error, 503 y no se guarda nada. |
| CA-22 | Las evidencias no se envían a Content Safety. |
| CA-23 | Sin configuración la revisión está apagada y todo sigue como en la fase 1. |
| CA-24 | Un objeto, un mensaje, una biografía o un nombre con una grosería o un insulto denigrante (incluidas las variantes de RF-27) da 400 con el motivo. |
| CA-25 | Los textos legítimos de RF-28 se aceptan. |
