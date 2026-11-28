#!/usr/bin/env bash
# deploy/ha/issue-cert.sh — emite el certificado de Let's Encrypt EN VM1 para el
# nombre DNS del balanceador público (modo «dos VMs»; docs/migracion-cuenta-nueva.md §6).
#
#   bash cloudshell-run.sh <commit> deploy/ha/issue-cert.sh <dns-del-balanceador> <correo-del-proyecto>
#
# El desafío HTTP-01 llega al puerto 80 del balanceador, cuya regla NAT lo envía
# SOLO a VM1 (infra/modules/ha-load-balancer.bicep): certbot --standalone escucha
# en el 80 de VM1 unos segundos y se apaga. VM2 no emite nada: recibe el
# certificado de VM1 (deploy/certbot-deploy-hook.sh -> deploy/ha/vm1-push.sh).
# Idempotente: si ya hay certificado para ese nombre, no lo vuelve a pedir.
set -euo pipefail

[ "$(id -u)" -eq 0 ] || { echo "ejecuta como root" >&2; exit 1; }
HOST=${1:-}
MAIL=${2:-}
case "$HOST" in *.cloudapp.azure.com) ;; *) echo "uso: $0 <etiqueta>.<region>.cloudapp.azure.com <correo>" >&2; exit 1 ;; esac
case "$HOST" in *[!a-z0-9.-]*) echo "nombre DNS inválido" >&2; exit 1 ;; esac
case "$MAIL" in *@*.*) ;; *) echo "indica un correo de contacto" >&2; exit 1 ;; esac

if [ -f "/etc/letsencrypt/live/$HOST/fullchain.pem" ]; then
    echo "EXISTE el certificado de $HOST (no se vuelve a pedir)"
else
    command -v certbot >/dev/null || { echo "falta certbot: ejecuta deploy/bootstrap.sh en VM1" >&2; exit 1; }
    certbot certonly --standalone -d "$HOST" --non-interactive --agree-tos -m "$MAIL"
fi
openssl x509 -in "/etc/letsencrypt/live/$HOST/fullchain.pem" -noout -subject -enddate
echo "CERT_RESULT=ok"
