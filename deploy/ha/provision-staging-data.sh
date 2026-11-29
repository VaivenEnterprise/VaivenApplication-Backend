#!/usr/bin/env bash
# deploy/ha/provision-staging-data.sh — levanta en VM1 el MongoDB y el Redis de
# STAGING (proyecto «base») con la capa de dos VMs (docs/migracion-cuenta-nueva.md,
# paso 5). Equivale a los pasos manuales de docs/servicios.md para staging; el de
# producción es deploy/production/provision-data.sh. Se ejecuta EN VM1, como root,
# con `az vm run-command invoke` (mismo patrón que docs/produccion.md §2), que
# antepone estas variables:
#   BASE_B64      deploy/base/docker-compose.yml en base64
#   OVERRIDE_B64  deploy/ha/data-publish-staging.yml en base64
#   VM1_PRIVATE_IP  IP privada de VM1 (p. ej. 10.20.1.10)
# Requiere /opt/vaiven/base/.env (600) ya instalado con el traslado de secretos
# (o creado antes con deploy/base/init-env.sh) y el keyFile en
# /opt/vaiven/secrets/mongo-keyfile (lo deja deploy/bootstrap.sh).
# Idempotente. Nunca imprime valores secretos.
set -eu
D=/opt/vaiven/base
log() { echo "[staging-data] $*"; }
[ "$(id -u)" -eq 0 ] || { echo "ejecuta como root" >&2; exit 1; }
: "${BASE_B64:?falta BASE_B64}" "${OVERRIDE_B64:?falta OVERRIDE_B64}" "${VM1_PRIVATE_IP:?falta VM1_PRIVATE_IP}"
[ -f "$D/.env" ] || { echo "falta $D/.env (traslado de secretos o deploy/base/init-env.sh)" >&2; exit 1; }
[ -f /opt/vaiven/secrets/mongo-keyfile ] || { echo "falta /opt/vaiven/secrets/mongo-keyfile (bootstrap.sh)" >&2; exit 1; }
# TLS interno (spec 024): el compose monta el material de deploy/ha/tls-init.sh.
for f in staging/mongo/server.pem staging/redis/server.crt staging/redis/users.acl; do
    [ -f "/opt/vaiven/tls-private/$f" ] || { echo "falta /opt/vaiven/tls-private/$f: ejecuta antes deploy/ha/tls-init.sh init" >&2; exit 1; }
done

# El servicio redis lee /opt/vaiven/.env (enlace a base/.env).
[ -e /opt/vaiven/.env ] || ln -s "$D/.env" /opt/vaiven/.env

printf '%s' "$BASE_B64" | base64 -d >"$D/docker-compose.yml"
printf '%s' "$OVERRIDE_B64" | base64 -d >"$D/docker-compose.override.yml"
# La IP queda en el .env para que cualquier `up` posterior (update-base-stack.sh) la encuentre.
grep -q '^VM1_PRIVATE_IP=' "$D/.env" || printf 'VM1_PRIVATE_IP=%s\n' "$VM1_PRIVATE_IP" >>"$D/.env"

cd "$D"
docker compose --env-file "$D/.env" up -d 2>&1 | tail -4
for c in base-mongo-1 base-redis-1; do
    for _ in $(seq 1 40); do
        s=$(docker inspect -f '{{.State.Health.Status}}' "$c" 2>/dev/null || true)
        [ "$s" = healthy ] && break
        sleep 3
    done
    log "$c: ${s:-sin estado}"
done

# Replica set y usuario de la aplicación (contraseñas por variable de entorno).
set -a; . "$D/.env"; set +a
docker exec -i -e MP="$MONGO_ROOT_PASSWORD" -e AP="$MONGO_APP_PASSWORD" base-mongo-1 \
    mongosh --quiet --nodb <<"JS"
const c = connect("mongodb://root:" + process.env.MP + "@localhost:27017/admin?directConnection=true&tls=true&tlsCAFile=/etc/mongo/tls/ca.crt");
let rs = 0;
try { rs = c.adminCommand({ replSetGetStatus: 1 }).ok; } catch (e) { rs = 0; }
if (!rs) {
  const r = c.adminCommand({ replSetInitiate: { _id: "rs0", members: [{ _id: 0, host: "mongo:27017" }] } });
  print("replSetInitiate ok=" + r.ok);
} else { print("replica set ya iniciado"); }
for (let i = 0; i < 30; i++) {
  try { if (c.adminCommand({ hello: 1 }).isWritablePrimary) break; } catch (e) {}
  sleep(1000);
}
print("primario: " + c.adminCommand({ hello: 1 }).isWritablePrimary);
const s = c.getSiblingDB("vaiven_staging");
if (!s.getUser("vaiven_app")) {
  s.createUser({ user: "vaiven_app", pwd: process.env.AP, roles: [{ role: "readWrite", db: "vaiven_staging" }] });
  print("usuario vaiven_app creado (readWrite solo en vaiven_staging)");
} else { print("usuario vaiven_app ya existia"); }
JS
docker ps --filter name=base- --format '{{.Names}} {{.Status}}'
