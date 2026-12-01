# JWT ES256 con `kid` y rotación sin corte (spec 024, fase 4)

Este documento no contiene valores de claves. Todo valor aparece como `<marcador>`.

## 1. Qué cambia

| Antes | Ahora |
|---|---|
| HS256 con `JWT_ACCESS_SECRET` (secreto compartido: quien lo conoce puede **fabricar** tokens) | **ES256** (ECDSA P-256): la API firma con una clave privada; para verificar basta la pública |
| Sin `kid`: rotar el secreto invalidaba al instante todo token de acceso | Cabecera `kid`: dos claves válidas a la vez durante la rotación |

El token de acceso dura 15 min (`JWT_ACCESS_TTL`); la sesión larga es el refresh token, que es opaco y **no depende de la clave de firma**. Por eso, aunque un token de acceso falle, la app renueva sola con su refresh (comprobado en P-2, [`remediacion-2026-11.md`](remediacion-2026-11.md) §4): **ninguna rotación cierra sesiones**.

## 2. Variables

| Variable | Obligatoria | Qué es |
|---|---|---|
| `JWT_ACCESS_ALG` | no | `HS256` o `ES256`. Por omisión `ES256` si hay `JWT_SIGNING_KEY`; si no, `HS256` (sin cambios) |
| `JWT_SIGNING_KEY` | con ES256 | Clave **privada** PKCS#8 EC P-256: el PEM o, mejor, su **base64 en una sola línea** (cabe en Key Vault y en el `env_file`). Es secreto (`config.Secret`) |
| `JWT_SIGNING_KID` | con ES256 | Identificador (`A-Z a-z 0-9 . _ -`, 1 a 64). Va en la cabecera `kid` de cada token. La API **no arranca** con ES256 sin `kid` |
| `JWT_VERIFY_KEYS` | no | Claves **públicas** que solo verifican, `kid=base64(PEM público)` separadas por coma. Un `kid` repetido o igual al de firma impide arrancar |
| `JWT_ACCEPT_HS256` | no (`false`) | Con ES256, acepta además tokens HS256 firmados con `JWT_ACCESS_SECRET`. **Temporal**, solo para migrar |
| `JWT_ACCESS_SECRET` | con HS256 o `JWT_ACCEPT_HS256=true` | Como hasta ahora (≥ 32 caracteres) |

Verificación (siempre): solo se aceptan los algoritmos habilitados, `alg: none` se rechaza, la clave se busca por `kid` (desconocido o ausente → 401) y un token HS256 nunca se verifica con una clave pública (sin confusión de algoritmo). Un valor de clave inválido o con otra curva hace fallar el arranque con un error que **no** incluye la clave.

## 3. Generar la clave

En **VM1**, donde se ejecuta `kv-import.sh` (la clave privada no debe viajar por chat ni por correo):

```bash
go run ./cmd/admin jwt-keygen --out /root/jwt-2026-12.env      # o el binario admin de la imagen
```

- Escribe **solo** la privada en el archivo (modo 600, falla si existe): `JWT_SIGNING_KEY=<base64>` y `JWT_SIGNING_KID=<kid>`.
- Imprime por pantalla **solo lo público**: el `kid`, la línea `kid=<base64 público>` para `JWT_VERIFY_KEYS` y el PEM público.
- `--kid` permite elegir el nombre (por ejemplo `2026-12`); por omisión es una huella corta de la pública.

Guarda la línea `kid=<base64 público>`: se necesita en las rotaciones. Si se pierde, se deriva de la privada: `openssl pkey -in <pem> -pubout`.

## 4. Subirla a Key Vault (staging)

```bash
bash /opt/vaiven/bin/kv-import.sh staging /root/jwt-2026-12.env   # crea staging-JWT-SIGNING-KEY y staging-JWT-SIGNING-KID
shred -u /root/jwt-2026-12.env                                    # la privada ya vive en el vault
```

`kv-import.sh` exige la ventana de importación (`VAIVEN_KV_IMPORT=true`, [`key-vault-runbook.md`](key-vault-runbook.md) §4). Un secreto por variable: `JWT_SIGNING_KEY` → `staging-JWT-SIGNING-KEY`. Las no secretas (`JWT_ACCESS_ALG`, `JWT_ACCEPT_HS256`, `JWT_VERIFY_KEYS`) pueden ir en el mismo vault con el mismo método (`az keyvault secret set` o un archivo `.env` con ellas y `kv-import.sh`). Los valores caben en una línea: `kv-fetch.sh` rechaza saltos de línea, por eso la privada va en base64.

## 5. Migrar de HS256 a ES256 sin cortar sesiones

1. **Preparar** (vault): `JWT_SIGNING_KEY`, `JWT_SIGNING_KID`, `JWT_ACCESS_ALG=ES256`, `JWT_ACCEPT_HS256=true`. `JWT_ACCESS_SECRET` **se queda**.
2. **Desplegar** (cada VM, una a la vez, como siempre). Desde el primer arranque nuevo se firma ES256 y se siguen aceptando los HS256 vigentes, así que ninguna persona pierde sesión. Durante el despliegue escalonado un token ES256 que caiga en la réplica aún antigua recibe 401 y la app lo renueva con su refresh (el mismo comportamiento que en P-2); dura lo que tarda el despliegue.
3. **Verificar**: login de una cuenta de prueba, `/api/v1/me` = 200 y `/readyz` = `ready`; un token HS256 anterior sigue valiendo; la cabecera del token nuevo trae `alg=ES256` y el `kid` (se decodifica la primera parte en base64; no es secreto).
4. **Cerrar la transición**, **≥ 15 min después** de que las dos VM estén en ES256 (TTL del access; con margen, 20 min): quitar `JWT_ACCEPT_HS256` (o ponerlo en `false`) y desplegar. Desde ahí un token HS256 es 401, y un `JWT_ACCESS_SECRET` filtrado ya no sirve para fabricar tokens. Se puede borrar `JWT_ACCESS_SECRET` del vault después (ajustar `KV_REQUIRED` de `kv-fetch.sh`, que hoy lo exige por omisión).

**Reversión** antes del paso 4: poner `JWT_ACCESS_ALG=HS256` y quitar `JWT_SIGNING_KEY` y `JWT_SIGNING_KID`; los ES256 emitidos dejan de valer y la app renueva con su refresh.

## 6. Rotar la clave (cada 90 días o ante sospecha)

Orden pensado para que **ninguna réplica vea nunca un `kid` que no conoce**:

1. **Generar** la nueva (`jwt-keygen`, §3) y guardar su archivo en VM1 (600). **No importarla todavía**: `kv-import.sh` sobrescribiría `JWT_SIGNING_KEY` y `JWT_SIGNING_KID` activos. De momento solo se usa su parte pública (la línea `kid=<base64>` que imprime la herramienta).
2. **Publicar la nueva pública**: `JWT_VERIFY_KEYS=<kid-nuevo>=<base64 público nuevo>` (la firma sigue con la clave actual). Desplegar. Ahora todas las réplicas saben verificar el `kid` nuevo.
3. **Cambiar la firma**: importar el archivo de la clave nueva (`kv-import.sh staging <archivo>`, con la ventana de importación; `JWT_SIGNING_KEY` y `JWT_SIGNING_KID` pasan a ser los nuevos), borrar el archivo con `shred -u`, y poner `JWT_VERIFY_KEYS=<kid-anterior>=<base64 público anterior>`. Desplegar. Los tokens nuevos llevan el `kid` nuevo; los emitidos con la anterior siguen valiendo hasta que vencen.
4. **Retirar la anterior**, **≥ 15 min después** (20 con margen): vaciar `JWT_VERIFY_KEYS` y desplegar. Un token con el `kid` anterior es 401 y la app renueva con su refresh.
5. Anotar en `memoria.md` la fecha y el `kid` nuevo (nunca el valor) y actualizar el inventario criptográfico.

Si la clave anterior **se filtró**, salta el margen: en el paso 3 deja `JWT_VERIFY_KEYS` vacío. Los tokens de acceso firmados con ella dejan de valer al instante (401) y las personas no pierden la sesión porque su refresh sigue siendo válido.

## 7. Validación

- `internal/platform/security/jwt_es256_test.go`: firma y verificación ES256 con `kid`; rotación (anterior aceptada, retirada rechazada); `kid` desconocido o ausente → rechazado; `alg: none`; confusión de algoritmo (HS256 con la pública como secreto, en PEM, DER y base64); ES384; vencimiento; transición HS256; validación de claves (P-384, pública como privada, kid inválido); el error nunca incluye la clave.
- `internal/config/jwtkeys_test.go`: carga, `kid` obligatorio, claves inválidas, `JWT_VERIFY_KEYS`, sin `JWT_ACCESS_SECRET` con ES256 puro.
- `cmd/api/routes_es256_test.go`: todas las operaciones protegidas del contrato con el router real y ES256 (401 ante HS256 retirado, `kid` desconocido, `none`, confusión, firma alterada; 403 en administración con token válido de usuario) y la rotación sobre las rutas.
- `cmd/admin/jwt_keygen_test.go`: la privada solo en el archivo (600), nunca en stdout; no sobrescribe.
- `BenchmarkParseES256`: costo de verificar un token.
- Sin llaves versionadas: todas se generan en tiempo de ejecución.

## 8. Riesgos y límites

- La clave privada está en el entorno de la API (como cualquier secreto de `/run/vaiven/<entorno>.env`); la ganancia es que **la pública no sirve para fabricar tokens** y que se rota sin cortar. Que la API lea la clave directamente de Key Vault o de un archivo de secretos es la tarea F4-02.
- No hay endpoint JWKS: ningún cliente verifica tokens (la app los trata como opacos).
- Producción: mismos pasos con `production-*`, solo con orden expresa.
