# Cifrado por campo de datos personales — inventario y runbook (spec 024, T031)

Cierra, sin costo, el riesgo de que una copia de MongoDB (respaldo, volcado, acceso de lectura a la base) revele datos personales. El **teléfono** (`users.phone`) se guarda cifrado con AES-256-GCM; el dominio, los casos de uso y el contrato JSON no cambian.

## 1. Inventario de datos cifrados

| Campo | Colección | Algoritmo | Llave | AAD (ligado a) | Formato guardado |
|---|---|---|---|---|---|
| `phone` | `users` | AES-256-GCM, nonce aleatorio por valor | `PII_ENCRYPTION_KEY` (≥ 32 bytes; derivada con SHA-256 y contexto propio) | `<id de la cuenta>\|phone` | `v1:<id de llave>:<base64url(nonce‖texto)>` |
| `mfa.secret` | `users` | AES-256-GCM | `MFA_ENCRYPTION_KEY` | id de la cuenta | `v1:<id de llave>:<base64url>` (spec 019) |

Qué **no** se cifra por campo y por qué: `email` (clave de búsqueda e índice único; la búsqueda ciega con HMAC queda fuera de esta tarea porque el correo se consulta por igualdad en el login), `displayName` (público por diseño) y las contraseñas (ya son hashes argon2id). El teléfono no se consulta por valor en ningún repositorio, así que no hace falta un índice ciego (`phoneHash`); si una spec futura necesita buscar por teléfono, añadirá un HMAC con una llave derivada con HKDF.

Propiedades:

- **AAD por cuenta y campo:** copiar el valor cifrado a otra cuenta (o a otro campo) lo deja ilegible; el adaptador devuelve `ErrPhoneUnreadable` sin pánico y sin incluir el valor.
- **Llave propia:** distinta de `JWT_ACCESS_SECRET` y de `MFA_ENCRYPTION_KEY` (la configuración lo exige). Aunque se repitiera por error la cadena, el contexto de derivación distinto impide que una llave descifre lo de otra.
- **Rotación:** `PII_ENCRYPTION_KEY` nueva + `PII_ENCRYPTION_KEY_PREVIOUS` anterior; se descifra con ambas (por el id de llave del texto) y se cifra siempre con la nueva.
- **Lectura tolerante:** un valor sin prefijo `v1:` es texto en claro heredado (un teléfono válido solo lleva dígitos y «+», nunca «:»). Se devuelve tal cual y se re-cifra en la siguiente escritura o con `admin encrypt-pii`.
- **Baja de cuenta (spec 021):** sigue haciendo `$unset` de `phone`; nunca queda `null` ni texto cifrado.
- **Validador `$jsonSchema`:** `users.phone` es `string` (la forma estricta de la spec 021 quita `null`); el valor cifrado también es `string`.

## 2. Variables

| Variable | Valor | Efecto |
|---|---|---|
| `PII_ENCRYPTION_ENABLED` | `false` por omisión | Con `true` la API **cifra al escribir**. Con `false` escribe en claro, pero lee lo ya cifrado si hay llave. Permite desplegar el código antes de crear la llave. |
| `PII_ENCRYPTION_KEY` | ≥ 32 bytes | Obligatoria con `PII_ENCRYPTION_ENABLED=true`. Distinta de JWT y MFA. Con llave y bandera en `false`, la API solo descifra. |
| `PII_ENCRYPTION_KEY_PREVIOUS` | opcional | Solo para rotar. |

## 3. Runbook de despliegue (por entorno: primero staging)

Requisito: la API con este cambio ya desplegada con `PII_ENCRYPTION_ENABLED` ausente o en `false` (no cambia nada para las personas usuarias).

1. **Generar la llave dentro de la VM** (como se hizo con `MFA_ENCRYPTION_KEY`; nunca en una laptop ni en el chat): `openssl rand -hex 32`, agregarla como `PII_ENCRYPTION_KEY=` en `/opt/vaiven/<entorno>/.env` (modo 600). Distinta por entorno.
2. **Subirla a Key Vault:** `deploy/kv-import.sh <entorno> --dry-run` (debe listar `PII_ENCRYPTION_KEY` entre los nombres) y luego `deploy/kv-import.sh <entorno>`; ver `docs/seguridad/key-vault-runbook.md`. Sin copia en Key Vault, perder la llave deja los teléfonos cifrados irrecuperables: las personas tendrían que volver a escribirlo.
3. **Respaldo previo** de MongoDB (`docs/respaldos.md`); anotar la referencia.
4. **Recrear la API** con la llave presente (sigue sin cifrar al escribir) y comprobar `/health` y que `GET /me` devuelve el teléfono.
5. **Simulacro:** `admin encrypt-pii` (se ejecuta igual que `admin migrate-remove-nulls`, `docs/respaldos.md`). Imprime solo conteos: `revisados`, `en_claro`, `llave_anterior`, `llave_actual`, `ilegibles`. Debe salir con 0.
6. **Aplicar:** `admin encrypt-pii --apply --backup-ref "<referencia del respaldo>"` (en producción además `--yes-production`). Es idempotente: una segunda ejecución informa `cifró=0`.
7. **Activar la escritura cifrada:** `PII_ENCRYPTION_ENABLED=true` en el `.env` (y en Key Vault) y recrear la API. Verificar con una cuenta de prueba: `PATCH /me` con un teléfono y `GET /me` lo devuelve igual; en MongoDB el campo empieza con `v1:` (`db.users.countDocuments({phone: {$regex: /^\+?[0-9]{10,15}$/}})` debe dar 0).
8. **Verificar sin nulos:** `admin verify-no-nulls` sale con 0.

Rotación: poner la nueva en `PII_ENCRYPTION_KEY` y la vieja en `PII_ENCRYPTION_KEY_PREVIOUS`, recrear la API, ejecutar `admin encrypt-pii --apply --backup-ref ...` (re-cifra lo de la llave anterior; `llave_anterior` debe quedar en 0) y retirar la anterior.

Revertir: poner `PII_ENCRYPTION_ENABLED=false` solo detiene el cifrado de lo nuevo; lo ya cifrado exige conservar la llave. No hay comando de descifrado masivo a propósito.

## 4. Pruebas

Unitarias: `internal/platform/security/piicrypto_test.go` (ida y vuelta, AAD por cuenta y campo, otra llave, rotación, valores manipulados), `internal/config/pii_test.go` (reglas de llave), `internal/auth/adapter/mongo/pii_phone_test.go` y `cmd/admin/encrypt_pii_test.go`. Integración con MongoDB real (`-tags=integration`): `pii_phone_integration_test.go` verifica que el documento no contiene el teléfono en claro, la lectura, la actualización, el valor copiado a otra cuenta, la baja, y el dry-run, la aplicación, la idempotencia y la rotación de `encrypt-pii`.
