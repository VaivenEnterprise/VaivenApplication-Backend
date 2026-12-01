# Plan 019 — Identidad fuerte

**Estado:** propuesta para revisión del responsable y BE-A. El borrador de la spec y este plan requieren aprobación conforme al Art. I.

## 1. Entrega y compatibilidad

Publicar primero el contrato de autenticación. Preparar los controles con las banderas de RF-21 apagadas y comprobar el comportamiento de la app actual en ese estado. Activar en staging por separado el enrolamiento, MFA administrativo, reautenticación y avisos. Verificar el enrolamiento y la recuperación administrativa antes de exigir MFA a los administradores. Confirmar con móvil qué flujos interpreta y reintenta antes de activar las banderas correspondientes. La activación en producción requiere aprobación y una reversión ensayada en staging.

## 2. Capas y estado

`internal/auth/domain` define las reglas de factores, recuperación y vida absoluta de sesión. `internal/auth/usecase` consume puertos para el factor, sesiones, bloqueo y avisos. `internal/auth/adapter/mongo` guarda factores, pasos TOTP consumidos, hashes de recuperación y vínculos con las familias de refresh. Redis se reutiliza para los límites y la revocación según los puertos existentes. Los handlers validan el contrato y traducen el resultado. `cmd/admin` prepara el enrolamiento inicial según RF-06.

La vida absoluta se mide desde el inicio de la familia de sesión. La rotación conserva esa fecha. La revocación se aplica a la familia elegida y el objetivo de acceso revocado sigue siendo ≤ 60 s. Los cambios de contraseña y el cierre de sesión invalidan la prueba reciente. Auditar qué datos existen en sesiones anteriores y definir en el contrato la transición para datos incompletos antes de activar RF-15.

## 3. Contrato y decisiones pendientes

El contrato determina las formas y estados para enrolar y activar MFA, completar el segundo paso, recuperar acceso, reautenticar y administrar sesiones. Las rutas sensibles reutilizan el 401 de RF-10 y el alcance se contrasta con las rutas que existan en `develop`. La prueba reciente queda ligada a la familia, dura cinco minutos y exige TOTP para administración. El enrolamiento inicial y el segundo paso de login requieren un mecanismo acotado a ese fin sin permisos administrativos.

- [NEEDS CLARIFICATION: BE-A confirma el modelo de sesión que permite a un administrador sin factor iniciar el enrolamiento, quién puede restablecerlo y cómo se protege ese flujo.]
- [NEEDS CLARIFICATION: aprobar cantidad de códigos de recuperación, niveles y duración del bloqueo, y señal de dispositivo nuevo.]
- [NEEDS CLARIFICATION: confirmar las rutas existentes que cambian correo o contraseña y el tratamiento de familias antiguas sin fecha de inicio.]
- [NEEDS CLARIFICATION: confirmar origen, licencia y versión de la lista local de 100 000 contraseñas, junto con el mecanismo de actualización.]
- [NEEDS CLARIFICATION: coordinar con MO-A y MO-B la ventana de compatibilidad antes de activar las banderas en producción.]

## 4. Cifrado, rotación y concurrencia

Se propone cifrado autenticado con la biblioteca estándar y un identificador de clave junto al valor cifrado. BE-B instala por el canal actual la clave nueva junto con la anterior. Primero se verifica en ambas réplicas la lectura de los dos identificadores. Después, las nuevas escrituras usan la clave nueva y los factores existentes se recifran de forma idempotente, sin devolver ni registrar secretos. La clave anterior se retira después de verificar que todos los factores se leen con la nueva y que la reversión sigue disponible. La ventana, el mecanismo de recifrado y la prueba de reversión se revisan con BE-A y BE-B antes de implementarlos.

Consumir en MongoDB el paso TOTP o el código de recuperación en una escritura condicional. Comprobar que dos réplicas no puedan aceptar el mismo código y que la protección siga activa cuando Redis falle. En los flujos sensibles, exigir la prueba reciente antes de invocar el caso de uso. Los eventos contienen el tipo, el resultado y el identificador de petición según RF-20.

## 5. Pruebas, costos y constitución

Usar la biblioteca estándar, Argon2id, MongoDB, Redis y los corredores de CI existentes. El plan no introduce dependencias ni servicios de pago. Probar concurrencia entre réplicas, expiración, recuperación, degradación de Redis y compatibilidad con todas las banderas apagadas. Medir el p95 en staging contra el mismo conjunto de casos con el control apagado y encendido. Exigir cobertura mínima de 80 % en dominio y casos de uso.

| Artículo | Evidencia prevista |
|---|---|
| I y IV | Aprobación de spec, plan y tareas, contrato previo y regresiones de compatibilidad. |
| II, III y XIV | Estado persistente en MongoDB, puertos existentes y pruebas con dos réplicas. |
| VI y VII | Cifrado, consumo único, logs verificados, límites y pruebas de abuso defensivas. |
| VIII y XIII | Herramientas actuales, staging primero y aprobación antes de producción. |
| XII y XV | Revisión con BE-A, coordinación con móvil y evidencia en la PR. |

---

## Anexo A — Fase 1 implementada (MFA TOTP; aprobada el 2026-11-29)

Documenta lo implementado en la Fase 1 y resuelve parte de las aclaraciones de §3 y §4: 10 códigos de recuperación; el enrolamiento inicial de administración usa una sesión solo de contraseña (`/me/mfa/*` no exige el factor); el restablecimiento lo hace la persona operadora (`docs/seguridad/mfa-administracion.md`). Alcance ampliado: el factor es **opcional para todas las personas** y obligatorio para `admin` con `MFA_REQUIRED_FOR_ADMIN=true`.

### 1. Resumen técnico

Segundo factor TOTP (RFC 6238: HMAC-SHA1, 6 dígitos, 30 s, ventana ±1) opcional para toda persona y obligatorio para las cuentas `admin` cuando `MFA_REQUIRED_FOR_ADMIN=true`. La sesión lleva el claim `amr` (`["pwd"]` o `["pwd","otp"]`) y `RequireRole(admin)` lo exige.

```
domain  → auth/domain/{totp.go, mfa.go}        (TOTP, códigos de recuperación, estado y errores; solo biblioteca estándar)
usecase → auth/usecase/mfa.go                  (EnrollMFA, ConfirmMFA, DisableMFA, LoginMFA; puertos MFAStore y SecretCipher)
adapter → auth/adapter/mongo/mfa_repo.go       (operaciones atómicas sobre users.mfa)
          auth/adapter/http/{handler,routes,dto,middleware}.go
          platform/security/{mfacrypto.go, jwt.go}   (AES-256-GCM, claim amr)
cmd     → cmd/api/main.go                      (cableado y WithMFARequired en requireAdmin)
```

### 2. Contrato (Art. IV.6; primera tarea)

| Ruta | Sesión | Notas |
|---|---|---|
| `POST /auth/login` | no | Con factor activo y contraseña correcta: 200 `MfaChallenge` (`mfaRequired`, `mfaToken`, `expiresIn`) sin sesión ni usuario. Sin factor: igual que hoy. |
| `POST /auth/login/mfa` | no | `{mfaToken, code}` → `AuthResult` con `amr ["pwd","otp"]`. `code` = TOTP de 6 dígitos o código de recuperación. |
| `POST /me/mfa/totp` | sí | `{password}` → `{otpauthUri, expiresIn}`. El secreto va cifrado y pendiente 10 min. |
| `POST /me/mfa/totp/confirm` | sí | `{code}` → `{recoveryCodes[10]}`, una sola vez. |
| `DELETE /me/mfa/totp` | sí | `{password, code}` → 204. Un admin no puede si la MFA de administración es obligatoria. |
| `GET /me`, `POST /auth/login`, `POST /auth/register` | — | `User.mfaEnabled` (nuevo, solo lectura). |
| `/admin/*` | sí | 403 `forbidden` con `details [{field:"mfa", issue:"enrollment_required"\|"required"}]` si la sesión no trae `otp`. |

No hay códigos de error nuevos (Art. IV.3). `api/openapi.yaml` pasa de 0.12.0 a **0.13.0** (compatible) y el empaquetado `internal/adapter/http/docs/openapi.yaml` se regenera con `make docs-bundle`.

### 3. Modelo de datos (Art. II y VI)

Subdocumento opcional `users.mfa` (sin colección nueva, sin índice nuevo):

```
mfa: {
  secret:     "v1:<id de llave>:<base64>"   // secreto TOTP cifrado, solo si el factor está activo
  pending:    "v1:..."  pendingAt: date     // enrolamiento sin confirmar (vence a los 10 min)
  enabledAt:  date                          // fecha de activación
  lastStep:   long                          // último paso TOTP aceptado (anti-replay)
  recovery:   [ "<sha256 hex>", ... ]       // hashes de los códigos sin usar
  challenges: [ { hash, expiresAt, attempts }, ... ]   // mfaToken emitidos (máx. 3), solo su hash
}
```

- **Sin `null`:** cada campo se omite si no hay valor (`omitempty`) y se quita con `$unset`; el validador `$jsonSchema` de `users` (`mfaSchema()`) declara todos los campos como opcionales y sin `null`, así que `verify-no-nulls` sigue pasando. `refresh_tokens` gana un `mfa` booleano opcional (la familia recuerda que pasó el segundo factor).
- **Baja de cuenta (spec 021):** `UserRepo.Deactivate` hace `$unset` de `mfa` en la misma transacción. Los `mfaToken` pendientes desaparecen con él.
- **Atomicidad (Art. XIV.2):** todo vive en MongoDB; Redis solo cuenta intentos y nunca decide. Cada operación es un `UpdateOne` condicional:
  - anti-replay: `AdvanceMFAStep` filtra `mfa.lastStep < paso`; dos envíos simultáneos del mismo código no pasan los dos;
  - código de recuperación: `$pull` con filtro por el hash; solo uno de dos usos simultáneos modifica el documento;
  - `mfaToken`: `$pull` por hash; un solo uso;
  - activación: filtra por el secreto pendiente exacto, así que un enrolamiento nuevo invalida la confirmación del anterior.

### 4. Seguridad

| Tema | Decisión |
|---|---|
| **Cifrado del secreto** | AES-256-GCM, nonce aleatorio de 96 bits, llave derivada con SHA-256 de `MFA_ENCRYPTION_KEY` y un contexto fijo; el texto lleva versión y un id de llave. La **cuenta es dato adicional autenticado** (AAD): un secreto copiado a otra cuenta no descifra. |
| **Rotación de la llave** | 1) Poner la llave nueva en `MFA_ENCRYPTION_KEY` y la vieja en `MFA_ENCRYPTION_KEY_PREVIOUS`; reiniciar. 2) Los secretos viejos se descifran con la anterior por el id de llave; los nuevos se cifran con la nueva. 3) Para que la anterior se pueda retirar, cada persona debe desactivar y volver a enrolar (aún no hay re-cifrado en bloque: queda como tarea futura). 4) Retirar `MFA_ENCRYPTION_KEY_PREVIOUS` solo cuando no quede nadie con la llave vieja. |
| **Códigos de recuperación** | 10 por cuenta, 80 bits cada uno (`XXXX-XXXX-XXXX-XXXX`). Se guardan con **SHA-256** (desvío de RNF-04, D-5 de la spec): con esa entropía no hay ataque de diccionario y argon2id costaría 10 verificaciones por intento. |
| **Anti-fuerza bruta** | (1) por `mfaToken`: 5 códigos erróneos lo consumen; (2) por cuenta: `MFA_ATTEMPTS_PER_ACCOUNT` (10) cada 15 min en Redis con respaldo local, también en enrolar, confirmar y desactivar; (3) por IP: el límite de auth de `login/mfa`, con contador propio. |
| **Enumeración** | El primer paso responde igual de rápido y con el mismo mensaje; el segundo factor solo se revela tras la contraseña correcta (RNF-07). |
| **Tokens** | El `mfaToken` es `<idCuenta>.<128 bits aleatorios>`; solo se guarda el SHA-256. No es un token de sesión: `Authenticate` lo rechaza. |
| **Falla cerrada** | Una cuenta con factor activo no inicia sesión si el servicio no está configurado (503), y `RequireRole` exige `otp` aunque el token traiga `role: admin`. |
| **Logs** | Eventos `mfa.enrolled`, `mfa.disabled`, `mfa.failed` (resultado `denied` o `replayed`), `mfa.recovery_used`, `mfa.enroll_started`, `authz.mfa_required` y `ratelimit.blocked`, todos con `middleware.LogSecurityEvent` y sujeto seudónimo. Nunca secretos, códigos, URI ni correo. |
| **Sin caché** | Las respuestas con secretos o `mfaToken` llevan `Cache-Control: no-store`. |

### 5. Configuración

| Variable | Valor por omisión | Notas |
|---|---|---|
| `MFA_ENCRYPTION_KEY` | — | ≥ 32 bytes, distinta de `JWT_ACCESS_SECRET`. **Obligatoria** en staging y production y con `MFA_REQUIRED_FOR_ADMIN=true`; opcional en development y test (sin ella las rutas `/me/mfa/totp` responden 503). Tipo `config.Secret`: nunca se imprime. |
| `MFA_ENCRYPTION_KEY_PREVIOUS` | — | Solo descifra, para rotar. |
| `MFA_REQUIRED_FOR_ADMIN` | `true` en staging y production; `false` en development y test | `RequireRole(admin)` exige `amr` con `otp`. |
| `MFA_ATTEMPTS_PER_ACCOUNT` | 10 | Intentos de código por cuenta cada 15 min. |

`deploy/production/provision-data.sh` genera una `MFA_ENCRYPTION_KEY` propia para producción (no copia la de staging). Los workflows y laboratorios que arrancan la API con `APP_ENV=development` o `test` no cambian.

### 6. Plan de arranque (administración)

`docs/seguridad/mfa-administracion.md` detalla el orden. Resumen: (1) poner `MFA_ENCRYPTION_KEY` en el `.env` del entorno y desplegar con `MFA_REQUIRED_FOR_ADMIN=false`; (2) cada admin inicia sesión, se enrola y confirma; (3) comprobar que entra a `/admin/*` con el segundo paso; (4) quitar la línea `false` (o ponerla en `true`) y reiniciar. Con la bandera en `true` y un admin sin enrolar, sus llamadas a `/admin/*` responden 403 hasta que se enrole (puede: las rutas de enrolamiento no exigen el factor).

### 7. Móvil (coordinar con MO-A / MO-B)

1. `POST /auth/login` puede devolver `{mfaRequired: true, mfaToken}` en lugar de `{user, tokens}`: distinguir por `mfaRequired` y pedir el código.
2. Pantallas de enrolamiento (QR desde `otpauthUri`, confirmar, mostrar los 10 códigos una vez) y de segundo paso.
3. Tratar el 403 con `details[0].field == "mfa"` como «hay que enrolarse o iniciar sesión con el código», **no** como sesión vencida.
4. Mientras no exista la pantalla, un admin con `MFA_REQUIRED_FOR_ADMIN=true` no usa `/admin/*` desde la app (los usuarios sin MFA no cambian).

### 8. Riesgos y mitigaciones

| Riesgo | Mitigación |
|---|---|
| Admins sin acceso a `/admin/*` al activar la bandera | Orden de arranque del §6; la bandera se enciende después de enrolar. |
| Pérdida de la llave de cifrado | Custodia de BE-B en el manejo de secretos por entorno; sin ella las personas enroladas deben volver a enrolarse (los admins con la bandera encendida quedarían fuera: ver el runbook). |
| Reloj del servidor desfasado | NTP en la VM; ventana ±1 paso. |
| Pérdida del teléfono de un admin | Códigos de recuperación; restablecimiento por la persona operadora (runbook). |
| Un atacante con la contraseña agota los intentos de la cuenta (DoS) | El bloqueo es temporal (15 min) y el límite aplica solo al código; la contraseña sola ya no abre nada. |

### 9. Pruebas

Unitarias (`domain`: vectores de RFC 6238, ventana, códigos de recuperación; `security`: cifrado, rotación, `amr`; `usecase`: flujo, replay, concurrencia, límites, eventos sin secretos), HTTP (rutas, límites, `RequireRole` con `amr`), contrato (`routes_security_test`: 77 operaciones, 67 protegidas, las 6 de `/admin` rechazadas sin `otp`) e integración con MongoDB real (flujo completo, replay concurrente, recuperación, 429, baja con borrado de `mfa`, sin `null`).
