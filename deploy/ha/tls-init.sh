#!/usr/bin/env bash
# deploy/ha/tls-init.sh — CA privada y certificados de MongoDB y Redis (spec 024,
# fase 1; cierra H4). Corre EN VM1, como root. Idempotente. Nunca imprime claves
# ni contraseñas.
#
#   bash tls-init.sh init              CA (si falta) + certificados de staging y production
#                                      + archivos ACL de Redis + CA pública para las APIs
#   bash tls-init.sh status            vencimientos y huellas (sin claves)
#   bash tls-init.sh check             sale con 1 si algún certificado vence en < 30 días
#   bash tls-init.sh renew [--force]   reemite los certificados de servidor (misma CA)
#   bash tls-init.sh acl <env>         regenera el ACL de Redis de ese entorno
#   bash tls-init.sh prep <env>        añade DATA_TLS_ALLOW_PLAINTEXT=true al .env de la API
#                                      (ventana de migración; ver el runbook)
#   bash tls-init.sh env <env>         reescribe el .env de la API para TLS (copia .env.pre-tls)
#   bash tls-init.sh revert-env <env>  restaura el .env desde .env.pre-tls
#
# <env> = staging | production. Qué crea (todo bajo $VAIVEN_ROOT, por omisión /opt/vaiven):
#   tls-private/ca/ca.key            clave de la CA (root, 0400): NUNCA sale de VM1
#   tls-private/ca/ca.crt            certificado de la CA (público)
#   tls-private/<env>/mongo/         server.pem (cert + clave) y ca.crt   -> /etc/mongo/tls
#   tls-private/<env>/redis/         server.crt, server.key, ca.crt, users.acl -> /etc/redis/tls
#   ca-public/ca.crt                 la CA pública; la API la monta en /tls (VM1 y, por
#                                    vm1-push.sh ca, VM2)
# Cada entorno tiene su propio par de claves de servidor (Art. XIII.6); comparten la
# CA porque solo es la raíz de confianza. Los certificados de servidor llevan como SAN
# los nombres de servicio de Compose (mongo, redis), localhost y la IP privada de VM1
# (VM1_PRIVATE_IP; por omisión la de ha.env). Dependencias: openssl y coreutils.
set -euo pipefail

ROOT=${VAIVEN_ROOT:-/opt/vaiven}
PRIV=$ROOT/tls-private
PUB=$ROOT/ca-public
SVC_UID=${TLS_SERVICE_UID:-999} # usuario mongodb y redis de las imágenes oficiales
CA_DAYS=3650
CERT_DAYS=365
WARN_DAYS=30

die() { echo "tls-init: $*" >&2; exit 1; }
log() { echo "[tls-init] $*"; }
[ "$(id -u)" -eq 0 ] || die "ejecuta como root"
command -v openssl >/dev/null || die "falta openssl"

getv() { if [ -f "$2" ]; then grep -m1 "^$1=" "$2" | cut -d= -f2- || true; fi; }

vm1_ip() {
    local ip=${VM1_PRIVATE_IP:-}
    [ -n "$ip" ] || ip=$(getv VM1_PRIVATE_IP "$ROOT/ha/ha.env")
    case "$ip" in "" | *[!0-9.]*) die "falta VM1_PRIVATE_IP (variable o $ROOT/ha/ha.env)" ;; esac
    echo "$ip"
}

# Entorno -> archivo de contraseñas de datos, .env de la API y usuario de Redis.
env_check() {
    case "${1:-}" in staging | production) ;; *) die "uso: $0 $CMD <staging|production>" ;; esac
}
data_env() { if [ "$1" = production ]; then echo "$ROOT/production/data.env"; else echo "$ROOT/base/.env"; fi; }
api_env() { echo "$ROOT/$1/.env"; }
redis_user() { echo "vaiven_$1"; }

make_ca() {
    install -d -m 0700 "$PRIV" "$PRIV/ca"
    if [ -f "$PRIV/ca/ca.key" ] && [ -f "$PRIV/ca/ca.crt" ]; then
        log "CA existente (no se toca)"
        return
    fi
    umask 077
    openssl genrsa -out "$PRIV/ca/ca.key" 3072 2>/dev/null
    openssl req -x509 -new -key "$PRIV/ca/ca.key" -sha256 -days "$CA_DAYS" \
        -subj "/O=VAIVEN/CN=VAIVEN CA privada de datos" \
        -addext "basicConstraints=critical,CA:TRUE,pathlen:0" \
        -addext "keyUsage=critical,keyCertSign,cRLSign" \
        -out "$PRIV/ca/ca.crt"
    chmod 0400 "$PRIV/ca/ca.key"
    chmod 0444 "$PRIV/ca/ca.crt"
    log "CA creada (la clave queda en $PRIV/ca, 0400 root)"
}

publish_ca() {
    install -d -m 0755 "$PUB"
    install -m 0444 "$PRIV/ca/ca.crt" "$PUB/ca.crt.tmp"
    mv -f "$PUB/ca.crt.tmp" "$PUB/ca.crt"
}

# issue <ruta-base-sin-extensión> <CN>: genera clave y certificado (SAN completo).
issue() {
    local base=$1 cn=$2 ip ext
    ip=$(vm1_ip)
    ext=$(mktemp)
    cat >"$ext" <<EOF
basicConstraints=critical,CA:FALSE
keyUsage=critical,digitalSignature,keyEncipherment
extendedKeyUsage=serverAuth,clientAuth
subjectAltName=DNS:mongo,DNS:redis,DNS:localhost,IP:127.0.0.1,IP:$ip
EOF
    umask 077
    openssl genrsa -out "$base.key" 2048 2>/dev/null
    openssl req -new -key "$base.key" -subj "/O=VAIVEN/CN=$cn" -out "$base.csr"
    openssl x509 -req -in "$base.csr" -CA "$PRIV/ca/ca.crt" -CAkey "$PRIV/ca/ca.key" \
        -CAcreateserial -CAserial "$PRIV/ca/ca.srl" -days "$CERT_DAYS" -sha256 \
        -extfile "$ext" -out "$base.crt" 2>/dev/null
    rm -f "$ext" "$base.csr"
}

make_server_certs() { # make_server_certs <env> [force]
    local e=$1 force=${2:-} d tmp
    d=$PRIV/$e
    install -d -m 0700 "$d"
    install -d -m 0750 -o "$SVC_UID" -g "$SVC_UID" "$d/mongo" "$d/redis"
    tmp=$(mktemp -d)
    # shellcheck disable=SC2064
    trap "rm -rf '$tmp'" RETURN
    if [ -n "$force" ] || [ ! -f "$d/mongo/server.pem" ] || ! openssl x509 -checkend $((WARN_DAYS * 86400)) -noout -in "$d/mongo/server.pem" >/dev/null 2>&1; then
        issue "$tmp/mongo" mongo
        cat "$tmp/mongo.crt" "$tmp/mongo.key" >"$tmp/server.pem"
        install -m 0400 -o "$SVC_UID" -g "$SVC_UID" "$tmp/server.pem" "$d/mongo/server.pem.new"
        mv -f "$d/mongo/server.pem.new" "$d/mongo/server.pem"
        log "$e: certificado de MongoDB emitido (vence en $CERT_DAYS días)"
    else
        log "$e: certificado de MongoDB vigente (no se toca)"
    fi
    install -m 0444 -o "$SVC_UID" -g "$SVC_UID" "$PRIV/ca/ca.crt" "$d/mongo/ca.crt"
    if [ -n "$force" ] || [ ! -f "$d/redis/server.crt" ] || ! openssl x509 -checkend $((WARN_DAYS * 86400)) -noout -in "$d/redis/server.crt" >/dev/null 2>&1; then
        issue "$tmp/redis" redis
        install -m 0444 -o "$SVC_UID" -g "$SVC_UID" "$tmp/redis.crt" "$d/redis/server.crt.new"
        install -m 0400 -o "$SVC_UID" -g "$SVC_UID" "$tmp/redis.key" "$d/redis/server.key.new"
        mv -f "$d/redis/server.key.new" "$d/redis/server.key"
        mv -f "$d/redis/server.crt.new" "$d/redis/server.crt"
        log "$e: certificado de Redis emitido (vence en $CERT_DAYS días)"
    else
        log "$e: certificado de Redis vigente (no se toca)"
    fi
    install -m 0444 -o "$SVC_UID" -g "$SVC_UID" "$PRIV/ca/ca.crt" "$d/redis/ca.crt"
}

# ACL de Redis: `default` apagado y un usuario por entorno, limitado a sus claves
# vaiven:<env>: y a los comandos que usa la API (internal/platform/redis). Solo
# lleva el SHA-256 de la contraseña. internal/platform/redis/tls_integration_test.go
# prueba esta misma lista contra un Redis real: si cambias una, cambia la otra.
make_acl() { # make_acl <env>
    local e=$1 pw hash f
    pw=$(getv REDIS_PASSWORD "$(data_env "$e")")
    [ -n "$pw" ] || die "no hay REDIS_PASSWORD en $(data_env "$e")"
    hash=$(printf '%s' "$pw" | openssl dgst -sha256 | awk '{print $NF}')
    install -d -m 0750 -o "$SVC_UID" -g "$SVC_UID" "$PRIV/$e/redis"
    f=$(mktemp)
    printf 'user default off\nuser %s on #%s ~vaiven:%s:* resetchannels -@all +@read +@write +@keyspace +@scripting +@connection +ping -@dangerous\n' \
        "$(redis_user "$e")" "$hash" "$e" >"$f"
    install -m 0400 -o "$SVC_UID" -g "$SVC_UID" "$f" "$PRIV/$e/redis/users.acl.new"
    mv -f "$PRIV/$e/redis/users.acl.new" "$PRIV/$e/redis/users.acl"
    rm -f "$f"
    log "$e: ACL de Redis escrito (usuario $(redis_user "$e"); sin usuario default)"
}

expiry() { openssl x509 -enddate -noout -in "$1" | cut -d= -f2; }

CMD=${1:-}
case "$CMD" in
    init)
        make_ca
        publish_ca
        for e in staging production; do
            make_server_certs "$e"
            if [ -f "$(data_env "$e")" ]; then make_acl "$e"; else log "$e: sin $(data_env "$e") todavía; el ACL se genera con «acl $e»"; fi
        done
        log "listo. Siguiente paso: aplicar el compose con TLS (runbook)."
        ;;
    status)
        [ -f "$PRIV/ca/ca.crt" ] || die "no hay CA: ejecuta init"
        echo "CA:        vence $(expiry "$PRIV/ca/ca.crt")  sha256 $(openssl x509 -fingerprint -sha256 -noout -in "$PRIV/ca/ca.crt" | cut -d= -f2 | cut -c1-23)…"
        for e in staging production; do
            for f in mongo/server.pem redis/server.crt; do
                [ -f "$PRIV/$e/$f" ] && echo "$e/$f: vence $(expiry "$PRIV/$e/$f")" || echo "$e/$f: FALTA"
            done
            [ -f "$PRIV/$e/redis/users.acl" ] && echo "$e/redis/users.acl: presente" || echo "$e/redis/users.acl: FALTA"
        done
        ;;
    check)
        bad=0
        for f in "$PRIV/ca/ca.crt" "$PRIV"/*/mongo/server.pem "$PRIV"/*/redis/server.crt; do
            [ -f "$f" ] || continue
            if ! openssl x509 -checkend $((WARN_DAYS * 86400)) -noout -in "$f" >/dev/null 2>&1; then
                echo "VENCE EN MENOS DE $WARN_DAYS DÍAS: ${f#"$PRIV"/}" >&2
                bad=1
            fi
        done
        [ "$bad" -eq 0 ] && log "todos los certificados vigentes por más de $WARN_DAYS días"
        exit "$bad"
        ;;
    renew)
        [ -f "$PRIV/ca/ca.key" ] || die "no hay CA: ejecuta init"
        force=""; [ "${2:-}" = --force ] && force=1
        for e in staging production; do make_server_certs "$e" "$force"; done
        log "los certificados nuevos se cargan al reiniciar mongo y redis (runbook, «Renovación»)"
        ;;
    acl)
        env_check "${2:-}"
        make_acl "$2"
        ;;
    prep)
        env_check "${2:-}"
        f=$(api_env "$2")
        [ -f "$f" ] || die "no existe $f"
        grep -q '^DATA_TLS_ALLOW_PLAINTEXT=' "$f" || printf '\nDATA_TLS_ALLOW_PLAINTEXT=true\n' >>"$f"
        log "$2: DATA_TLS_ALLOW_PLAINTEXT=true (temporal; «env $2» lo quita)"
        ;;
    env)
        env_check "${2:-}"
        e=$2
        f=$(api_env "$e")
        [ -f "$f" ] || die "no existe $f"
        [ -f "$f.pre-tls" ] || install -m 0600 "$f" "$f.pre-tls"
        user=$(redis_user "$e")
        tmp=$(mktemp)
        # Solo se cambia el esquema y el usuario de REDIS_URL (la contraseña sigue igual),
        # se añaden las rutas de la CA y se quita la excepción temporal.
        sed -E \
            -e '/^(MONGO_TLS_CA_FILE|REDIS_TLS_CA_FILE|DATA_TLS_ALLOW_PLAINTEXT)=/d' \
            -e "s#^REDIS_URL=redis://[^:@/]*:#REDIS_URL=rediss://$user:#" \
            "$f" >"$tmp"
        grep -q '^REDIS_URL=rediss://' "$tmp" || { rm -f "$tmp"; die "$f no tiene una REDIS_URL con la forma redis://[usuario]:contraseña@host"; }
        printf 'MONGO_TLS_CA_FILE=/tls/ca.crt\nREDIS_TLS_CA_FILE=/tls/ca.crt\n' >>"$tmp"
        own=$(stat -c '%u:%g' "$f")
        install -m 0600 -o "${own%:*}" -g "${own#*:}" "$tmp" "$f"
        rm -f "$tmp"
        log "$e: $f reescrito para TLS (copia previa: $f.pre-tls, 600). Variables, sin valores:"
        cut -d= -f1 "$f" | grep -E 'TLS|REDIS_URL|MONGO_URI' | sort -u
        ;;
    revert-env)
        env_check "${2:-}"
        f=$(api_env "$2")
        [ -f "$f.pre-tls" ] || die "no existe $f.pre-tls"
        own=$(stat -c '%u:%g' "$f")
        install -m 0600 -o "${own%:*}" -g "${own#*:}" "$f.pre-tls" "$f"
        printf '\nDATA_TLS_ALLOW_PLAINTEXT=true\n' >>"$f"
        log "$2: $f restaurado desde $f.pre-tls (con DATA_TLS_ALLOW_PLAINTEXT=true para la reversión)"
        ;;
    *)
        die "uso: $0 init | status | check | renew [--force] | acl <env> | prep <env> | env <env> | revert-env <env>"
        ;;
esac
