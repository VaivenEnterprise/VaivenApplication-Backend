#!/usr/bin/env bash
# deploy/remote-deploy.sh — pasos de despliegue que corren DENTRO de la VM, como
# root (spec 017; mismos pasos que scripts/deploy.sh, Art. XIII.5).
#
# Lo usa .github/workflows/deploy-staging.yml: el runner antepone a este archivo
# las variables de abajo y lo ejecuta con `az vm run-command invoke`
# (RunShellScript), sin SSH ni el puerto 22. También sirve por SSH:
#   ssh vm 'sudo env MODE=deploy TAG=abc1234 ... bash -s' < deploy/remote-deploy.sh
#
# Variables:
#   MODE            deploy | rollback
#   ENV_NAME        staging | production. production lo despliega solo
#                   .github/workflows/deploy-production.yml (imagen firmada y verificada
#                   por digest, entorno con revisores; spec 018, T032); a mano solo
#                   existe el rollback de emergencia scripts/deploy-production.sh
#   API_PORT        8443 en staging, 443 en production (se valida)
#   AZURE_HOST      nombre DNS del certificado (vaiven-staging.westus2.cloudapp.azure.com;
#                   en el modo dos VMs, el nombre del balanceador público)
#   ROLE            data (por omisión) | app. Modo «dos VMs» (docs/migracion-cuenta-nueva.md):
#                   data = VM1, con MongoDB y Redis locales y certbot; app = VM2, solo API:
#                   crea las redes de Compose vacías (no hay bases locales) y NO emite ni
#                   renueva certificados: los recibe de VM1 (deploy/ha/vm1-push.sh)
#   TAG             (deploy) commit corto; la imagen queda como vaiven-api:<TAG>
#   PULL_IMAGE      (deploy, opcional) referencia del registro, p. ej.
#                   ghcr.io/vaivenenterprise/vaiven-api:<TAG>; sin ella la imagen
#                   vaiven-api:<TAG> ya debe estar cargada (docker load por SSH)
#   REGISTRY_USER   (opcional) usuario para PULL_IMAGE
#   REGISTRY_TOKEN  (opcional) token de lectura; viaja a `docker login` por stdin
#                   y la sesión vive en un DOCKER_CONFIG temporal que se borra
#   COMPOSE_B64     (deploy, opcional) deploy/docker-compose.yml en base64
#   HOOK_B64        (deploy, opcional) deploy/certbot-deploy-hook.sh en base64
#   SECRETS_SOURCE  env (por omisión) | keyvault. Con keyvault (spec 024, fase 2) el env de
#                   la API se genera en tmpfs (/run/vaiven/<entorno>.env, 600) con
#                   deploy/kv-fetch.sh y la identidad administrada de la VM, y no se lee
#                   $REMOTE_DIR/.env. Falla cerrado: sin Key Vault no se toca la API en marcha
#   KV_B64          (deploy, opcional) tar.gz base64 de deploy/kv-*.sh; se instala en
#                   /opt/vaiven/bin. Un rollback usa los ya instalados
#
# La última línea de la salida es siempre VAIVEN_DEPLOY_RESULT=<resultado>:
#   deployed     la imagen nueva responde /healthz y /api/v1/meta con su versión
#   rolled_back  la nueva falló y se volvió a previous-tag (que sí responde)
#   failed       falló y no se pudo volver atrás (o no había a qué volver)
# Run Command no propaga el código de salida, por eso el workflow lee esa línea.
# Nunca imprime ni crea /opt/vaiven/<entorno>/.env.
# La CA pública de las bases (/opt/vaiven/ca-public/ca.crt) debe existir si el .env
# define MONGO_TLS_CA_FILE o REDIS_TLS_CA_FILE (spec 024).
set -euo pipefail

MODE=${MODE:-deploy}
ENV_NAME=${ENV_NAME:-staging}
API_PORT=${API_PORT:-8443}
AZURE_HOST=${AZURE_HOST:-vaiven-staging.westus2.cloudapp.azure.com}
ROLE=${ROLE:-data}
SECRETS_SOURCE=${SECRETS_SOURCE:-env}
KV_BIN=/opt/vaiven/bin
REMOTE_DIR=/opt/vaiven/$ENV_NAME
RESULT=failed

log() { printf '[remote-deploy %s] %s\n' "$ENV_NAME" "$*"; }

DOCKER_CONFIG=$(mktemp -d)
export DOCKER_CONFIG
# shellcheck disable=SC2317 # se invoca desde el trap EXIT
cleanup() {
    rm -rf "$DOCKER_CONFIG"
    unset REGISTRY_TOKEN
    echo "VAIVEN_DEPLOY_RESULT=$RESULT"
}
trap cleanup EXIT

[ "$(id -u)" -eq 0 ] || { log "debe correr como root"; exit 1; }
case "$MODE" in deploy|rollback) ;; *) log "MODE inválido: $MODE"; exit 1 ;; esac
case "$ENV_NAME:$API_PORT" in
    staging:8443 | production:443) ;;
    *) log "entorno o puerto inválido: $ENV_NAME:$API_PORT (staging:8443 o production:443)"; exit 1 ;;
esac
# Producción solo acepta imágenes por digest (la firma la verificó el workflow).
if [ "$ENV_NAME" = production ] && [ "$MODE" = deploy ]; then
    case "${PULL_IMAGE:-}" in *@sha256:[0-9a-f]*) ;; *) log "producción exige PULL_IMAGE por digest (imagen@sha256:...)"; exit 1 ;; esac
fi
case "$ROLE" in data|app) ;; *) log "ROLE inválido: $ROLE (data o app)"; exit 1 ;; esac
case "$SECRETS_SOURCE" in env|keyvault) ;; *) log "SECRETS_SOURCE inválido: $SECRETS_SOURCE (env o keyvault)"; exit 1 ;; esac

# Archivo de secretos de la API: el .env de siempre, o el que genera Key Vault en tmpfs.
if [ "$SECRETS_SOURCE" = keyvault ]; then
    ENV_FILE=/run/vaiven/$ENV_NAME.env
    if [ -n "${KV_B64:-}" ]; then
        install -d -m 0750 "$KV_BIN"
        printf '%s' "$KV_B64" | base64 -d | tar -xz -C "$KV_BIN" --no-same-owner
        chmod 0750 "$KV_BIN"/kv-*.sh
    fi
    [ -x "$KV_BIN/kv-fetch.sh" ] || { log "faltan los scripts de Key Vault en $KV_BIN (KV_B64)"; exit 1; }
else
    ENV_FILE=$REMOTE_DIR/.env
    [ -f "$ENV_FILE" ] || { log "falta $ENV_FILE (ver deploy/.env.example)"; exit 1; }
fi

# Con Key Vault, regenera el archivo en cada arranque (también en rollback). Si el vault
# no responde, falla ANTES de tocar la API que está corriendo.
prepare_secrets() {
    [ "$SECRETS_SOURCE" = keyvault ] || return 0
    "$KV_BIN/kv-fetch.sh" "$ENV_NAME" || { log "Key Vault no entregó los secretos de $ENV_NAME; no se toca la API"; return 1; }
}

# VM2 (ROLE=app) no tiene bases locales: la API se une a una red externa que aquí
# queda vacía (la conexión a MongoDB y Redis va por la IP privada de VM1 en .env).
ensure_app_network() {
    local net=base_vaiven-net
    if [ "$ENV_NAME" = production ]; then net=vaiven-production-net; fi
    docker network inspect "$net" >/dev/null 2>&1 || docker network create "$net" >/dev/null
}

compose_up() {
    if [ "$ROLE" = app ]; then ensure_app_network; fi
    prepare_secrets || return 1
    # Capa opcional de logs hacia Log Analytics (spec 024, fase 3): solo si existe.
    local files=(-f docker-compose.yml)
    if [ -f "$REMOTE_DIR/docker-compose.logging.yml" ]; then files+=(-f docker-compose.logging.yml); fi
    if [ "$SECRETS_SOURCE" = keyvault ]; then
        # --env-file cubre la interpolación (VAIVEN_NETWORK, etc.) y VAIVEN_ENV_FILE el env_file del servicio.
        (cd "$REMOTE_DIR" && VAIVEN_ENV="$ENV_NAME" API_IMAGE_TAG="$1" API_PORT="$API_PORT" VAIVEN_ENV_FILE="$ENV_FILE" \
            docker compose "${files[@]}" --env-file "$ENV_FILE" up -d --remove-orphans api)
    else
        (cd "$REMOTE_DIR" && VAIVEN_ENV="$ENV_NAME" API_IMAGE_TAG="$1" API_PORT="$API_PORT" \
            docker compose "${files[@]}" up -d --remove-orphans api)
    fi
}

# Espera hasta 60 s a que la API responda por HTTPS validando el certificado
# (sin -k). --resolve conecta a 127.0.0.1 pero verifica el nombre real.
wait_healthy() {
    local want=$1 base="https://$AZURE_HOST:$API_PORT" meta
    local curl_vm=(curl -fsS --max-time 5 --resolve "$AZURE_HOST:$API_PORT:127.0.0.1")
    for _ in $(seq 1 30); do
        if "${curl_vm[@]}" "$base/healthz" >/dev/null 2>&1; then
            meta=$("${curl_vm[@]}" "$base/api/v1/meta" 2>/dev/null || true)
            if [ -z "$want" ] || printf '%s' "$meta" | grep -q "\"version\":\"$want\""; then
                log "OK: /healthz responde por HTTPS${want:+ con la versión $want}"
                return 0
            fi
        fi
        sleep 2
    done
    log "FALLA: la API no respondió en 60 s${want:+ con la versión $want}"
    docker logs --tail 20 "vaiven-$ENV_NAME-api-1" 2>&1 | tail -20 || true
    return 1
}

rollback_to_previous() {
    local previous
    previous=$(cat "$REMOTE_DIR/previous-tag" 2>/dev/null || true)
    if [ -z "$previous" ] || ! docker image inspect "vaiven-api:$previous" >/dev/null 2>&1; then
        log "no hay una imagen anterior a la que volver"
        return 1
    fi
    log "volviendo a vaiven-api:$previous"
    compose_up "$previous"
    echo "$previous" >"$REMOTE_DIR/current-tag"
    wait_healthy "$previous"
}

if [ "$MODE" = rollback ]; then
    if rollback_to_previous; then RESULT=rolled_back; fi
    exit 0
fi

: "${TAG:?falta TAG}"
case "$TAG" in *[!0-9a-f]*) log "TAG debe ser un commit corto en hexadecimal"; exit 1 ;; esac

# 1. Imagen: del registro (con sesión temporal) o ya cargada.
if [ -n "${PULL_IMAGE:-}" ]; then
    if [ -n "${REGISTRY_TOKEN:-}" ]; then
        printf '%s' "$REGISTRY_TOKEN" |
            docker login "${PULL_IMAGE%%/*}" -u "${REGISTRY_USER:-ci}" --password-stdin >/dev/null
    fi
    log "descargando $PULL_IMAGE"
    docker pull -q "$PULL_IMAGE" >/dev/null
    docker logout "${PULL_IMAGE%%/*}" >/dev/null 2>&1 || true
    docker tag "$PULL_IMAGE" "vaiven-api:$TAG"
    docker rmi "$PULL_IMAGE" >/dev/null 2>&1 || true # solo quita el alias
fi
docker image inspect "vaiven-api:$TAG" >/dev/null 2>&1 || { log "no existe vaiven-api:$TAG"; exit 1; }

# 2. Compose y hook del certificado (como scripts/deploy.sh).
install -d -m 0750 -o deploy -g deploy "$REMOTE_DIR"
if [ -n "${COMPOSE_B64:-}" ]; then
    printf '%s' "$COMPOSE_B64" | base64 -d >"$REMOTE_DIR/docker-compose.yml.new"
    install -m 0644 -o deploy -g deploy "$REMOTE_DIR/docker-compose.yml.new" "$REMOTE_DIR/docker-compose.yml"
    rm -f "$REMOTE_DIR/docker-compose.yml.new"
fi
if [ -n "${HOOK_B64:-}" ] && [ "$ROLE" = data ]; then
    hook=/etc/letsencrypt/renewal-hooks/deploy/vaiven-api.sh
    install -d -m 0755 "$(dirname "$hook")"
    printf '%s' "$HOOK_B64" | base64 -d >"$hook.new"
    install -m 0755 "$hook.new" "$hook"
    rm -f "$hook.new"
    [ -f /opt/vaiven/certs/privkey.pem ] || AZURE_HOST="$AZURE_HOST" "$hook"
fi

if [ "$ROLE" = app ] && [ ! -f /opt/vaiven/certs/privkey.pem ]; then
    log "falta /opt/vaiven/certs: VM1 debe enviarlo antes (deploy/ha/vm1-push.sh cert)"
    exit 1
fi

# TLS interno hacia MongoDB y Redis (spec 024): si el .env pide una CA, compose monta
# /opt/vaiven/ca-public en /tls; sin ese archivo la API no arrancaría. En VM1 lo deja
# deploy/ha/tls-init.sh init; en VM2, vm1-push.sh ca.
if [ "$SECRETS_SOURCE" = keyvault ]; then prepare_secrets || exit 1; fi
if grep -qE '^(MONGO|REDIS)_TLS_CA_FILE=' "$ENV_FILE" && [ ! -f /opt/vaiven/ca-public/ca.crt ]; then
    log "falta /opt/vaiven/ca-public/ca.crt: en VM1 ejecuta deploy/ha/tls-init.sh init; en VM2, vm1-push.sh ca"
    exit 1
fi

# 3. current-tag / previous-tag (no se pisa previous-tag al repetir el mismo commit).
current=$(cat "$REMOTE_DIR/current-tag" 2>/dev/null || true)
old_previous=$(cat "$REMOTE_DIR/previous-tag" 2>/dev/null || true)
if [ -n "$current" ] && [ "$current" != "$TAG" ]; then
    echo "$current" >"$REMOTE_DIR/previous-tag"
fi
echo "$TAG" >"$REMOTE_DIR/current-tag"

# 4. Arranque (corte de unos segundos) y verificación; si falla, rollback.
log "arrancando vaiven-api:$TAG"
if compose_up "$TAG" && wait_healthy "$TAG"; then
    RESULT=deployed
    # Solo se conservan la imagen actual y la anterior DE CADA ENTORNO (disco de
    # la VM): la limpieza de uno nunca borra la imagen ni la reversión del otro.
    keep=" $TAG $(cat /opt/vaiven/*/current-tag /opt/vaiven/*/previous-tag 2>/dev/null | tr '
' ' ') "
    docker image ls vaiven-api --format '{{.Tag}}' | while read -r t; do
        case "$keep" in *" $t "*) ;; *) docker rmi "vaiven-api:$t" >/dev/null 2>&1 || true ;; esac
    done
    exit 0
fi

log "la versión nueva falló"
if rollback_to_previous; then
    RESULT=rolled_back
    # Deja las etiquetas como estaban antes de este intento.
    if [ -n "$old_previous" ]; then echo "$old_previous" >"$REMOTE_DIR/previous-tag"; fi
fi
exit 0
