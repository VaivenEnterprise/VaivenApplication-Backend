# Runbook — TLS interno hacia MongoDB y Redis (spec 024, fase 1; cierra H4)

Alcance: **staging**. Producción usa los mismos pasos con otros nombres (§8) y **solo se aplica con orden expresa**. Todo corre desde Azure Cloud Shell con `scripts/cloudshell-run.sh` (sin SSH) o con `az vm run-command`; cada llamada a Azure la aprueba una persona (Art. XIII.4). Nada de esto borra recursos ni volúmenes.

Variables de la sesión de Cloud Shell:

```bash
C=<commit de la rama feat/SPEC-24-Fase-1 con los scripts>   # raw.githubusercontent.com acepta cualquier commit del repositorio
PREV=<commit desplegado hoy en develop>                       # para la reversión
RG=rg-vaiven-ha; export RG
B=https://raw.githubusercontent.com/VaivenEnterprise/VaivenApplication-Backend/$C
run1() { VM=vaiven1-vm bash cloudshell-run.sh "$C" "$@"; }    # un script del repo, en VM1
```

## 1. Qué cambia

| Pieza | Antes | Después |
| --- | --- | --- |
| MongoDB | puerto 27017 en claro, usuario y contraseña | `--tlsMode requireTLS`; certificado de servidor firmado por la CA propia; mismo usuario y contraseña |
| Redis | 6379 en claro, `requirepass` | `port 0` + `tls-port 6379`; ACL con el usuario `vaiven_staging` y sin `default` |
| API de VM1 | `mongo:27017`, `redis://…@redis:6379` | igual host, con TLS: `MONGO_TLS_CA_FILE`, `rediss://vaiven_staging:…@redis:6379` |
| API de VM2 | `10.20.1.10:27017`/`:6379` en claro | `10.20.1.10` con TLS (SAN con la IP privada) |
| Material | — | `/opt/vaiven/tls-private/` (solo VM1, root); `/opt/vaiven/ca-public/ca.crt` (VM1 y VM2) |

Las contraseñas **no cambian**; el ACL guarda solo su SHA-256. La clave de la CA (`tls-private/ca/ca.key`, 0400 root) **nunca sale de VM1**.

## 2. Antes de empezar (sin corte)

1. El PR de la fase 1 está aprobado; la rama tiene verde la CI (incluida la integración con TLS).
2. **Respaldo** de staging (cifrado, con conteos): `run1 scripts/backup.sh staging`. Anota la línea `conteos:`.
3. **Estado de partida** (guárdalo): `docker ps --format '{{.Names}} {{.Status}}'` en ambas VMs y `https://<apiHost>:8443/readyz` = `ready`.
4. **Excepción temporal** para que la imagen nueva arranque en VM2 mientras el tráfico sigue en claro, y reinstalar el receptor de VM2 para que acepte la orden `ca`:

   ```bash
   run1 deploy/ha/tls-init.sh prep staging                     # añade DATA_TLS_ALLOW_PLAINTEXT=true al .env de VM1
   run1 deploy/ha/vm1-push.sh env staging                      # lo copia a VM2 (adaptado)
   PUB=$(VM=vaiven1-vm bash cloudshell-run.sh $C deploy/ha/vm1-push.sh setup 10.20.1.10 10.20.1.11 | grep '^ssh-ed25519')
   VM=vaiven2-vm bash cloudshell-run.sh $C deploy/ha/vm2-receive.sh --install "$PUB"
   ```

   `setup` es idempotente: conserva la llave y solo vuelve a mostrar la pública.
5. No ejecutes `scripts/update-base-stack.sh` entre este punto y el §4: aplicaría el compose con TLS antes de tener los certificados.

## 3. Fusionar y desplegar la imagen (sin corte)

Fusionar el PR en `develop`: `deploy-staging.yml` despliega VM1 y luego VM2. Con `DATA_TLS_ALLOW_PLAINTEXT=true` la API arranca con el tráfico todavía en claro y anuncia el aviso en el arranque. Verifica `/readyz` = `ready` y que el aviso aparece: `docker logs vaiven-staging-api-1 2>&1 | grep -c DATA_TLS_ALLOW_PLAINTEXT` ≥ 1.

## 4. Ventana (≤ 15 min; la API pierde las bases entre el paso 4.2 y el 4.5)

**4.1 CA y certificados** (sin corte): `run1 deploy/ha/tls-init.sh init`. Debe decir «CA creada», los certificados de staging y de producción emitidos y «ACL de Redis escrito (usuario vaiven_staging; sin usuario default)». Revisa `run1 deploy/ha/tls-init.sh status`.

**4.2 Bases con TLS** (corte de datos de ~30–60 s al recrear `mongo` y `redis`):

```bash
curl -fsSL "$B/deploy/base/docker-compose.yml" -o base-docker-compose.yml
curl -fsSL "$B/deploy/ha/data-publish-staging.yml" -o ha-data-publish-staging.yml
curl -fsSL "$B/deploy/ha/provision-staging-data.sh" -o ha-provision-staging-data.sh
{ echo "VM1_PRIVATE_IP=10.20.1.10"; echo "BASE_B64=$(base64 -w0 base-docker-compose.yml)"; echo "OVERRIDE_B64=$(base64 -w0 ha-data-publish-staging.yml)"; cat ha-provision-staging-data.sh; } > staging.payload.sh
az vm run-command invoke -g $RG -n vaiven1-vm --command-id RunShellScript --scripts @staging.payload.sh --query "value[0].message" -o tsv
```

Esperado: `base-mongo-1: healthy`, `base-redis-1: healthy`, «replica set ya iniciado», «primario: true», «usuario vaiven_app ya existia». Si `mongo` no queda `healthy` en 2 minutos, ve directo a la reversión (§6).

**4.3 `.env` de VM1** para TLS: `run1 deploy/ha/tls-init.sh env staging` (guarda `.env.pre-tls`, cambia `REDIS_URL` a `rediss://vaiven_staging:…`, añade las dos rutas de la CA y quita la excepción temporal). Imprime solo nombres de variables.

**4.4 CA y `.env` a VM2**: `run1 deploy/ha/vm1-push.sh ca` y `run1 deploy/ha/vm1-push.sh env staging`. Esperado: «CA recibida en /opt/vaiven/ca-public» y «recibido /opt/vaiven/staging/.env (600)».

**4.5 Recrear las APIs** (VM1 y VM2; carga la CA y las URL nuevas):

```bash
for vm in vaiven1-vm vaiven2-vm; do
  az vm run-command invoke -g $RG -n $vm --command-id RunShellScript --query "value[0].message" -o tsv --scripts '
    set -e; cd /opt/vaiven/staging
    VAIVEN_ENV=staging API_IMAGE_TAG=$(cat current-tag) API_PORT=8443 docker compose up -d --force-recreate api
    sleep 8; docker ps --filter name=vaiven-staging-api --format "{{.Names}} {{.Status}}"'
done
```

## 5. Verificación (criterio CA-04)

Registra la evidencia en `memoria.md`.

1. **La API y las bases**: en cada VM, `curl -fsS --resolve <apiHost>:8443:127.0.0.1 https://<apiHost>:8443/readyz` → `ready` (MongoDB y Redis `ok`). Con el balanceador, 10 peticiones a `/readyz` sin un 503.
2. **TLS correcto desde VM2** (verifica cadena y nombre contra la IP privada):

   ```bash
   az vm run-command invoke -g $RG -n vaiven2-vm --command-id RunShellScript --query "value[0].message" -o tsv --scripts '
     for p in 27017 6379; do
       echo | openssl s_client -connect 10.20.1.10:$p -CAfile /opt/vaiven/ca-public/ca.crt -verify_ip 10.20.1.10 -verify_return_error 2>&1 | grep -E "Verification|Protocol  :|Cipher    :"
     done'
   ```

   Esperado en ambos: `Verification: OK` y TLSv1.2 o v1.3.
3. **El puerto en claro se rechaza** desde VM2:

   ```bash
   az vm run-command invoke -g $RG -n vaiven2-vm --command-id RunShellScript --query "value[0].message" -o tsv --scripts '
     for p in 6379 27017; do
       n=$(timeout 4 bash -c "exec 3<>/dev/tcp/10.20.1.10/$p; printf \"PING\r\n\" >&3; timeout 2 cat <&3 | wc -c")
       echo "puerto $p en claro: $n bytes de respuesta"
     done'
   ```

Esperado: `0 bytes` en ambos (el servidor cierra la conexión al no ser TLS; nunca debe aparecer `+PONG` ni `-NOAUTH`).
4. **Sin errores de TLS** en los registros: `docker logs --since 15m base-mongo-1 2>&1 | grep -ci 'SSL\|TLS.*error'` ≈ 0 después del arranque; `docker logs --since 15m base-redis-1 2>&1 | grep -ci 'error'` = 0.
5. **Usuario `default` apagado y prefijo**: `docker exec base-redis-1 sh -c 'redis-cli --tls --cacert /etc/redis/tls/ca.crt --user default ping'` → `NOAUTH`/`WRONGPASS`; con `vaiven_staging` y su contraseña, `SET otra:clave 1` → `NOPERM`.
6. **Excepción retirada**: `grep -c DATA_TLS_ALLOW_PLAINTEXT /opt/vaiven/staging/.env` = 0 en ambas VMs; un respaldo nuevo funciona (`run1 scripts/backup.sh staging`, mismos conteos).
7. **Humo**: `scripts/smoke.sh` contra staging.

## 6. Reversión (≈ 5 minutos; no pierde datos)

Desde cualquier punto de la ventana:

1. Compose anterior (sin TLS) con el commit `$PREV`: repite el §4.2 usando `B=…/$PREV` (los archivos de `$PREV`).
2. `.env` de VM1: `run1 deploy/ha/tls-init.sh revert-env staging` (restaura `.env.pre-tls` y deja `DATA_TLS_ALLOW_PLAINTEXT=true`, que la imagen nueva necesita para hablar en claro con VM2).
3. `.env` de VM2: `run1 deploy/ha/vm1-push.sh env staging`.
4. Recrear las APIs (§4.5).
5. Comprueba `/readyz` y vuelve a abrir el PR con el hallazgo. Los certificados y el ACL en `/opt/vaiven/tls-private` pueden quedarse: no se usan sin el compose nuevo.

Si falla **antes** del §4.2, basta con `revert-env` (o dejar `prep`): el tráfico nunca dejó de ser en claro.

## 7. Renovación y mantenimiento

- **Calendario**: certificados de servidor 365 días; revisión mensual con `run1 deploy/ha/tls-init.sh check` (sale 1 si algo vence en < 30 días; se puede llamar desde `scripts/alert-scan.sh`).
- **Renovar**: `run1 deploy/ha/tls-init.sh renew` (reemite solo lo que vence pronto; `renew --force` reemite todo, p. ej. si cambia la IP privada de VM1). La CA no cambia, así que **las APIs no necesitan nada nuevo**.
- **Cargar los certificados nuevos** (reinicio de ≈ 30 s de `mongo` y `redis`; haz el reinicio en una ventana corta y verifica con el §5.1): `docker restart base-mongo-1 base-redis-1` (producción: `vaiven-production-data-mongo-1` y `vaiven-production-data-redis-1`).
- **Cambia la contraseña de Redis**: actualiza `REDIS_PASSWORD` en el `.env` de datos y en el de la API, `run1 deploy/ha/tls-init.sh acl staging`, reinicia `redis` y recrea las APIs.
- **Rotar la CA** (cada ≤ 10 años o ante sospecha de compromiso de VM1): mover `tls-private/ca` aparte, `init` (crea CA y certificados nuevos), `vm1-push.sh ca`, reiniciar `mongo` y `redis` y recrear las APIs en una misma ventana, porque durante unos minutos los clientes y el servidor no confían entre sí.
- **Pérdida de la clave de la CA**: se emite una CA nueva como arriba; nada depende de la clave vieja.

## 8. Producción (solo con orden expresa)

Mismo orden con: `tls-init.sh prep|env production`, `vm1-push.sh env production`, compose `deploy/production/docker-compose.yml` y `provision-data.sh` (payload del `docs/migracion-cuenta-nueva.md` §6), puertos 27117/6479, `API_PORT=443`, `/opt/vaiven/production`, contenedores `vaiven-production-data-mongo-1` y `vaiven-production-data-redis-1`, usuario de Redis `vaiven_production`. Planifica su propia ventana: no se aplica junto con staging.
