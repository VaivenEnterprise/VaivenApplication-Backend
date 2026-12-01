#!/usr/bin/env bash
# deploy/ha/vm2-receive.sh — receptor de VM2 (modo «dos VMs»; docs/migracion-cuenta-nueva.md).
#
# VM1 le envía por SSH, por la IP privada de la VNet, solo dos cosas:
#   cert                 tar con fullchain.pem y privkey.pem -> /opt/vaiven/certs
#   ca                   la CA PÚBLICA de MongoDB y Redis -> /opt/vaiven/ca-public/ca.crt (spec 024)
#   env staging|production   el .env de la API de ese entorno -> /opt/vaiven/<entorno>/.env
# No hay shell: la llave de VM1 en authorized_keys de `vaivensync` lleva
# `restrict,command="sudo /usr/local/sbin/vaiven-ha-receive \"$SSH_ORIGINAL_COMMAND\""`
# y sudoers solo permite este script. Ningún valor se imprime.
#
# Instalación (como root en VM2, una vez; ver el runbook, paso 5):
#   bash vm2-receive.sh --install "<llave pública de VM1>"
set -euo pipefail

API_UID=65532
SELF=/usr/local/sbin/vaiven-ha-receive

if [ "${1:-}" = --install ]; then
    [ "$(id -u)" -eq 0 ] || { echo "Ejecuta como root" >&2; exit 1; }
    pub=${2:-}
    case "$pub" in "ssh-ed25519 "*) ;; *) echo "uso: $0 --install \"ssh-ed25519 AAAA... comentario\"" >&2; exit 1 ;; esac
    case "$pub" in *[\"\\$\`]*) echo "la llave contiene caracteres no permitidos" >&2; exit 1 ;; esac
    id -u vaivensync >/dev/null 2>&1 || useradd -m -s /bin/bash vaivensync
    # cloudshell-run.sh antepone «set -- <args>»: no se copia, o fijaría los argumentos.
    awk 'NR <= 3 && /^set -- / { next } { print }' "$0" >"$SELF.new"
    install -m 0750 -o root -g root "$SELF.new" "$SELF" && rm -f "$SELF.new"
    echo "vaivensync ALL=(root) NOPASSWD: $SELF" >/etc/sudoers.d/vaiven-ha-receive
    chmod 0440 /etc/sudoers.d/vaiven-ha-receive
    visudo -cf /etc/sudoers.d/vaiven-ha-receive >/dev/null
    install -d -m 0700 -o vaivensync -g vaivensync /home/vaivensync/.ssh
    printf 'restrict,command="sudo %s \\"$SSH_ORIGINAL_COMMAND\\"" %s\n' "$SELF" "$pub" \
        >/home/vaivensync/.ssh/authorized_keys
    chown vaivensync:vaivensync /home/vaivensync/.ssh/authorized_keys
    chmod 0600 /home/vaivensync/.ssh/authorized_keys
    echo "Receptor instalado en $SELF (usuario vaivensync, solo cert y env)."
    exit 0
fi

[ "$(id -u)" -eq 0 ] || { echo "recibir: debe correr como root (vía sudo)" >&2; exit 1; }
cmd=${1:-}
umask 077
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

case "$cmd" in
    cert)
        # Solo esos dos nombres, sin rutas ni enlaces.
        tar -x -C "$tmp" --no-same-owner --no-same-permissions fullchain.pem privkey.pem
        for f in fullchain.pem privkey.pem; do
            [ -f "$tmp/$f" ] && [ ! -L "$tmp/$f" ] || { echo "recibir: falta $f" >&2; exit 1; }
        done
        install -d -m 0750 -o "$API_UID" -g "$API_UID" /opt/vaiven/certs
        install -m 0440 -o "$API_UID" -g "$API_UID" "$tmp/fullchain.pem" /opt/vaiven/certs/fullchain.pem.tmp
        install -m 0400 -o "$API_UID" -g "$API_UID" "$tmp/privkey.pem" /opt/vaiven/certs/privkey.pem.tmp
        mv -f /opt/vaiven/certs/fullchain.pem.tmp /opt/vaiven/certs/fullchain.pem
        mv -f /opt/vaiven/certs/privkey.pem.tmp /opt/vaiven/certs/privkey.pem
        echo "certificado recibido en /opt/vaiven/certs (la API lo recarga sola)"
        ;;
    ca)
        cat >"$tmp/ca.crt"
        # Debe ser exactamente un certificado PEM (nunca una clave).
        if grep -q 'PRIVATE KEY' "$tmp/ca.crt"; then echo "recibir: la CA no puede incluir claves" >&2; exit 1; fi
        openssl x509 -in "$tmp/ca.crt" -noout >/dev/null 2>&1 || { echo "recibir: no es un certificado" >&2; exit 1; }
        install -d -m 0755 /opt/vaiven/ca-public
        install -m 0444 "$tmp/ca.crt" /opt/vaiven/ca-public/ca.crt.tmp
        mv -f /opt/vaiven/ca-public/ca.crt.tmp /opt/vaiven/ca-public/ca.crt
        echo "CA recibida en /opt/vaiven/ca-public (la API la lee al arrancar)"
        ;;
    "env staging" | "env production")
        envname=${cmd#env }
        cat >"$tmp/env"
        [ -s "$tmp/env" ] || { echo "recibir: .env vacío" >&2; exit 1; }
        install -d -m 0750 -o deploy -g deploy "/opt/vaiven/$envname"
        install -m 0600 -o deploy -g deploy "$tmp/env" "/opt/vaiven/$envname/.env"
        echo "recibido /opt/vaiven/$envname/.env (600)"
        ;;
    *)
        echo "recibir: orden no permitida" >&2
        exit 1
        ;;
esac
