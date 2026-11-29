#!/usr/bin/env bash
# scripts/deploy-production.sh — ROLLBACK DE EMERGENCIA de producción, sin SSH
# (spec 013 T010; reducido en spec 018 T032, cierre de la alta H3).
#
#   bash deploy-production.sh --rollback     # vuelve a la imagen anterior de cada VM
#
# Producción YA NO se despliega con este script: una imagen nueva solo entra por
# .github/workflows/deploy-production.yml (imagen construida desde un commit de
# main, firmada, con firma y atestado verificados por digest y aprobación del
# entorno `production`). Este script no descarga ni acepta imágenes: únicamente
# reactiva `previous-tag`, la imagen que ya estaba en la VM y que pasó esa misma
# verificación cuando se desplegó. Por eso no puede poner en producción una
# imagen sin verificar. Cualquier otro argumento (p. ej. un commit) se rechaza.
#
# Se ejecuta en Azure Cloud Shell (Bash), con la sesión de `az` de quien opera.
# Usa deploy/remote-deploy.sh de la rama main (no de una rama cualquiera).
# Nunca lee ni imprime /opt/vaiven/production/.env.
#
# Variables opcionales: RG (rg-vaiven), VM (vm-vaiven), VMS (lista de VMs: la de
# datos primero; sustituye a VM en el modo de dos VMs), AZURE_HOST (nombre DNS
# del certificado: en el modo dos VMs, el del balanceador).
set -euo pipefail

REPO=VaivenEnterprise/VaivenApplication-Backend
RG=${RG:-rg-vaiven}
VM=${VM:-vm-vaiven}
AZURE_HOST=${AZURE_HOST:-vaiven-staging.westus2.cloudapp.azure.com}

die() { echo "deploy-production: $*" >&2; exit 1; }

[ $# -eq 1 ] && [ "$1" = --rollback ] ||
    die "solo admite --rollback. Para desplegar usa Actions -> Deploy production (imagen firmada y verificada por digest)"
command -v az >/dev/null || die "falta az (usa Azure Cloud Shell)"
command -v curl >/dev/null || die "falta curl"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

curl -fsSL "https://raw.githubusercontent.com/$REPO/main/deploy/remote-deploy.sh" -o "$work/remote-deploy.sh" ||
    die "no se pudo descargar deploy/remote-deploy.sh de main"
grep -q 'production:443' "$work/remote-deploy.sh" ||
    die "deploy/remote-deploy.sh de main no admite production"

# Modo «dos VMs» (docs/migracion-cuenta-nueva.md): VMS lista las VMs separadas por
# espacio, la de datos (VM1) primero. Por omisión, una sola VM.
VMS=${VMS:-$VM}
role=data
for vm in $VMS; do
    {
        # Primera línea: shebang de bash (Run Command corre el archivo directamente).
        echo '#!/usr/bin/env bash'
        printf 'export MODE=rollback ENV_NAME=production API_PORT=443 AZURE_HOST=%q ROLE=%q\n' \
            "$AZURE_HOST" "$role"
        cat "$work/remote-deploy.sh"
    } >"$work/payload.sh"

    echo "Ejecutando rollback en $vm ($role)..."
    out=$(az vm run-command invoke -g "$RG" -n "$vm" --command-id RunShellScript \
        --scripts "@$work/payload.sh" --query "value[0].message" -o tsv)
    printf '%s\n' "$out"

    result=$(printf '%s\n' "$out" | sed -n 's/^VAIVEN_DEPLOY_RESULT=//p' | tail -1)
    [ "$result" = rolled_back ] || die "resultado en $vm: ${result:-desconocido}"
    echo "Resultado en $vm: $result"
    role=app
done
