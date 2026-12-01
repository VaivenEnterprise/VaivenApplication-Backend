# MFA TOTP para administración — guía de arranque y operación (spec 019, Fase 1)

Cierra la alta **H2** (administradores sin segundo factor). La API exige que la sesión de una cuenta `admin` haya pasado un código TOTP (`amr` con `otp`) para usar cualquier ruta `/api/v1/admin/*`, cuando `MFA_REQUIRED_FOR_ADMIN=true`.

## 1. Qué cambia

| Variable | Valor | Efecto |
|---|---|---|
| `MFA_ENCRYPTION_KEY` | ≥ 32 bytes, distinta de `JWT_ACCESS_SECRET` | Cifra los secretos TOTP en reposo. **Sin ella la API no arranca** en staging, production ni con la bandera en `true`. |
| `MFA_REQUIRED_FOR_ADMIN` | `true` por omisión en staging y production | Sin el segundo factor en la sesión, `/admin/*` responde 403 `forbidden` con `details: [{field: "mfa", issue: "enrollment_required"}]` (aún sin factor) o `"required"` (con factor, falta el segundo paso). |
| `MFA_ENCRYPTION_KEY_PREVIOUS` | opcional | Solo para rotar la llave. |
| `MFA_ATTEMPTS_PER_ACCOUNT` | 10 | Intentos de código por cuenta cada 15 min. |

Los tokens emitidos antes del despliegue no traen `amr`: las sesiones de administración existentes dejan de servir en `/admin/*` hasta iniciar sesión de nuevo con el código. Las personas usuarias sin MFA no notan nada.

## 2. Orden de arranque (enrolar antes de activar)

Con la bandera en `true` y sin enrolar, **las administradoras quedan sin acceso a `/admin/*`** hasta enrolarse. Para no cortar la operación:

1. **Generar la llave** en la VM del entorno: `openssl rand -hex 32`, y agregarla como `MFA_ENCRYPTION_KEY` en `/opt/vaiven/<entorno>/.env` (modo 600). Distinta por entorno. Guardar una copia en el manejo de secretos por entorno (custodia: BE-B): sin la llave hay que volver a enrolar a todas las personas.
2. **Desplegar con la bandera apagada**: `MFA_REQUIRED_FOR_ADMIN=false` en el mismo `.env`. La API arranca y las rutas `/me/mfa/totp` funcionan; `/admin/*` sigue como hoy.
3. **Enrolar a cada administradora** (cuenta creada con `cmd/admin create-admin`, que ya sirve: inicia sesión con contraseña y puede enrolarse):
   1. `POST /api/v1/auth/login` → tokens.
   2. `POST /api/v1/me/mfa/totp` con `{"password": "..."}` → `otpauthUri`; mostrarlo como QR en una app autenticadora (Google Authenticator, Authy, 1Password…).
   3. `POST /api/v1/me/mfa/totp/confirm` con `{"code": "<6 dígitos>"}` → **10 códigos de recuperación**, que se muestran **una sola vez**. Guardarlos fuera del teléfono (gestor de contraseñas o papel).
   4. Volver a iniciar sesión: `POST /auth/login` devuelve `mfaRequired` y `POST /auth/login/mfa` con el código da la sesión con `otp`.
4. **Verificar** con la sesión con `otp`: `GET /api/v1/admin/incidents` responde 200.
5. **Activar**: quitar `MFA_REQUIRED_FOR_ADMIN=false` (o ponerlo en `true`) y recrear la API (`scripts/deploy.sh <entorno>`). Verificar que una sesión solo de contraseña responde 403 en `/admin/*` y que la de `otp` responde 200.

Hasta que la app móvil tenga las pantallas (coordinar con MO-A / MO-B), el enrolamiento y el segundo paso se hacen con la API (`curl` o Swagger UI en staging).

## 3. Rotar la llave de cifrado

1. Generar la nueva (`openssl rand -hex 32`).
2. Poner la nueva en `MFA_ENCRYPTION_KEY` y la vieja en `MFA_ENCRYPTION_KEY_PREVIOUS`; recrear la API. Los secretos viejos se siguen descifrando; los nuevos se cifran con la nueva.
3. Cada persona enrolada puede desactivar y volver a enrolar para pasar a la llave nueva. Las administradoras no pueden desactivar mientras la bandera esté en `true`: ver §4.
4. Cuando nadie dependa de la anterior, quitar `MFA_ENCRYPTION_KEY_PREVIOUS`.

> Pendiente (fuera de la Fase 1): un comando `cmd/admin` que re-cifre en bloque los secretos con la llave vigente.

## 4. Pérdida del teléfono o de la llave

- **Con códigos de recuperación:** `POST /auth/login/mfa` acepta un código de recuperación en lugar del TOTP (cada uno sirve una sola vez). Con la sesión resultante, la persona admin puede enrolar un dispositivo nuevo: no puede desactivar el factor, así que el procedimiento es el siguiente.
- **Sin códigos (restablecimiento por la persona operadora, con aprobación de una segunda persona administradora):** quitar el material del factor de esa cuenta en MongoDB y pedirle que se enrole de nuevo.
  ```js
  // mongosh, base del entorno; <id> = _id de la cuenta admin
  db.users.updateOne({ _id: ObjectId("<id>"), role: "admin" }, { $unset: { mfa: "" }, $inc: { version: 1 } })
  ```
  Hasta enrolarse, la cuenta recibe 403 `enrollment_required` en `/admin/*`. Registrar quién autorizó, cuándo y por qué en `memoria.md`.
- **Perdí `MFA_ENCRYPTION_KEY`:** los secretos guardados ya no se pueden verificar. Poner una llave nueva, ejecutar el `$unset` anterior para las cuentas con factor y volver a enrolar a todas. Para no depender de una sola persona, la llave debe tener copia en el manejo de secretos del entorno.
- **Sin ninguna administradora con acceso:** poner temporalmente `MFA_REQUIRED_FOR_ADMIN=false`, restablecer, volver a poner `true`. Es una excepción que se registra.

## 5. Qué se registra

Eventos de seguridad con el formato común (`event`, `result`, `severity`, `category`, `requestId`, sujeto seudónimo), sin secretos, códigos ni correo:

| Evento | Cuándo |
|---|---|
| `mfa.enroll_started` | se pidió el secreto (pendiente) |
| `mfa.enrolled` | se confirmó el primer código y se activó el factor |
| `mfa.disabled` | se desactivó el factor |
| `mfa.failed` | código incorrecto o contraseña incorrecta al enrolar o desactivar; `result: replayed` cuando se reutiliza un código TOTP ya aceptado |
| `mfa.recovery_used` | se consumió un código de recuperación (severidad alta: revisar que haya sido la persona) |
| `authz.mfa_required` | una cuenta admin sin `otp` intentó una ruta `/admin/*` |
| `ratelimit.blocked` | se agotaron los intentos de código de la cuenta |

Alertas sugeridas para BE-B (`respuesta-incidentes.md`): varios `mfa.failed` o un `mfa.recovery_used` sobre una cuenta admin.

## 6. Cómo probarlo en local

`MFA_ENCRYPTION_KEY` en `.env` (development puede dejar la bandera en `false`) y, para ver el rechazo, `MFA_REQUIRED_FOR_ADMIN=true`. Las pruebas (`go test ./internal/auth/... ./cmd/api` y, con MongoDB real, `go test -tags=integration ./internal/auth/adapter/http -run MFA`) cubren los vectores de RFC 6238, el replay concurrente y las 6 rutas `/admin/*`.
