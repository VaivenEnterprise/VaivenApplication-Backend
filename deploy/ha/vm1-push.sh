#!/usr/bin/env bash
# deploy/ha/vm1-push.sh — VM1 envía a VM2 el certificado y los .env de la API
# (modo «dos VMs»; docs/migracion-cuenta-nueva.md). Corre EN VM1 como root.
#
#   bash vm1-push.sh setup <ip-VM1> <ip-VM2>   # se instala, escribe ha.env y crea la llave (imprime solo la PÚBLICA)
#   bash vm1-push.sh cert                # copia el certificado de Let's Encrypt a VM2
#   bash vm1-push.sh ca                  # copia la CA PÚBLICA de MongoDB y Redis a VM2 (spec 024)
#   bash vm1-push.sh env staging         # copia /opt/vaiven/staging/.env adaptado a VM2
#   bash vm1-push.sh env production
#
# Configuración: /opt/vaiven/ha/ha.env (600), sin secretos:
#   VM1_PRIVATE_IP=10.20.1.10
#   VM2_PRIVATE_IP=10.20.1.11
# El .env de VM2 es el de VM1 con MONGO_URI y REDIS_URL apuntando a la IP privada
# de VM1 y los puertos publicados por deploy/ha/data-publish-*.yml; se usa
# directConnection=true porque el replica set se anunció como «mongo:27017», un
# nombre que solo existe dentro de la red de Compose de VM1. Con TLS interno (spec 024)
# REDIS_URL ya viene como rediss://usuario:contraseña@redis:6379 y se conserva el
# esquema y el usuario; MONGO_TLS_CA_FILE y REDIS_TLS_CA_FILE pasan sin cambio (la
# CA pública llega con «ca»). La clave de la CA nunca sale de VM1. Nunca imprime valores.
set -euo pipefail

HA_DIR=/opt/vaiven/ha
KEY=$HA_DIR/sync-key
CONF=$HA_DIR/ha.env

die() { echo "vm1-push: $*" >&2; exit 1; }
[ "$(id -u)" -eq 0 ] || die "ejecuta como root"
getv() { grep -m1 "^$1=" "$CONF" | cut -d= -f2- || true; }

case "${1:-}" in
    setup)
        # setup <ip-privada-VM1> <ip-privada-VM2>: se instala a sí mismo, escribe
        # ha.env, crea la llave y muestra la PÚBLICA para pasarla a vm2-receive.sh.
        v1=${2:-}; v2=${3:-}
        case "$v1$v2" in "" | *[!0-9.]*) die "uso: $0 setup <ip-VM1> <ip-VM2>" ;; esac
        [ -n "$v1" ] && [ -n "$v2" ] || die "uso: $0 setup <ip-VM1> <ip-VM2>"
        install -d -m 0700 "$HA_DIR"
        # cloudshell-run.sh antepone «set -- <args>»: no se copia, o fijaría los argumentos.
        awk 'NR <= 3 && /^set -- / { next } { print }' "$0" >"$HA_DIR/vm1-push.sh.new"
        install -m 0750 "$HA_DIR/vm1-push.sh.new" "$HA_DIR/vm1-push.sh" && rm -f "$HA_DIR/vm1-push.sh.new"
        printf 'VM1_PRIVATE_IP=%s\nVM2_PRIVATE_IP=%s\n' "$v1" "$v2" >"$CONF"
        chmod 0600 "$CONF"
        [ -f "$KEY" ] || ssh-keygen -q -t ed25519 -N '' -C vaiven-vm1-sync -f "$KEY"
        cat "$KEY.pub"
        exit 0
        ;;
esac

[ -f "$CONF" ] && [ -f "$KEY" ] || die "falta $CONF o $KEY (ver el runbook, paso 5)"
VM2=$(getv VM2_PRIVATE_IP)
VM1=$(getv VM1_PRIVATE_IP)
[ -n "$VM2" ] && [ -n "$VM1" ] || die "faltan VM1_PRIVATE_IP o VM2_PRIVATE_IP en $CONF"
vm2() {
    ssh -i "$KEY" -o BatchMode=yes -o ConnectTimeout=15 -o StrictHostKeyChecking=accept-new \
        -o UserKnownHostsFile="$HA_DIR/known_hosts" "vaivensync@$VM2" "$1"
}

case "${1:-}" in
    cert)
        SRC=${RENEWED_LINEAGE:-}
        if [ -z "$SRC" ]; then
            [ -n "${AZURE_HOST:-}" ] || die "indica AZURE_HOST (o RENEWED_LINEAGE desde certbot)"
            SRC=/etc/letsencrypt/live/$AZURE_HOST
        fi
        tar -c -h -C "$SRC" fullchain.pem privkey.pem | vm2 cert
        ;;
    ca)
        CA=/opt/vaiven/ca-public/ca.crt
        [ -f "$CA" ] || die "no existe $CA (ejecuta deploy/ha/tls-init.sh init)"
        # Solo el certificado público: la clave está en /opt/vaiven/tls-private, que no se toca.
        openssl x509 -in "$CA" -noout >/dev/null 2>&1 || die "$CA no es un certificado"
        vm2 ca <"$CA"
        ;;
    env)
        ENVNAME=${2:-}
        case "$ENVNAME" in
            staging) PORT_M=27017 PORT_R=6379 ;;
            production) PORT_M=27117 PORT_R=6479 ;;
            *) die "uso: $0 env <staging|production>" ;;
        esac
        SRCENV=/opt/vaiven/$ENVNAME/.env
        [ -f "$SRCENV" ] || die "no existe $SRCENV"
        # Solo se reescriben el host y los parámetros de conexión; el resto va igual.
        sed -E \
            -e "s#^(MONGO_URI=mongodb://[^@]+@)mongo:27017/([^?]+)\?.*authSource=([^&]+).*#\1$VM1:$PORT_M/\2?directConnection=true\&authSource=\3#" \
            -e "s#^(REDIS_URL=rediss?://[^@]*@)redis:6379#\1$VM1:$PORT_R#" \
            "$SRCENV" | vm2 "env $ENVNAME"
        ;;
    *)
        die "uso: $0 setup | cert | ca | env <staging|production>"
        ;;
esac
