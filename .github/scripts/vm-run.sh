#!/usr/bin/env bash
# Ejecuta deploy/remote-deploy.sh en cada VM con `az vm run-command invoke`
# (lo usa deploy-production.yml; spec 018, T032). Una VM por vez, la de datos
# primero. Anota en $DEPLOYED_FILE las VMs que quedaron con la versión nueva
# para que el rollback solo toque esas.
#
# Variables: MODE (deploy|rollback), VM_NAMES, AZURE_RESOURCE_GROUP, AZURE_HOST,
# API_PORT, ENV_NAME, y en deploy: TAG, PULL_IMAGE (imagen@sha256:...),
# REGISTRY_USER, REGISTRY_TOKEN. En rollback: ONLY_VMS (VMs a revertir).
set -euo pipefail
umask 077
: "${MODE:?}" "${VM_NAMES:?}" "${AZURE_RESOURCE_GROUP:?}" "${AZURE_HOST:?}" "${API_PORT:?}" "${ENV_NAME:?}"
case "$MODE" in deploy|rollback) ;; *) echo "::error::MODE inválido"; exit 1 ;; esac
if [ "$MODE" = deploy ]; then
  case "${PULL_IMAGE:?}" in *@sha256:[0-9a-f]*) ;; *) echo "::error::sin digest: no se despliega por etiqueta"; exit 1 ;; esac
  : "${TAG:?}" "${REGISTRY_USER:?}" "${REGISTRY_TOKEN:?}"
fi
tmp="${RUNNER_TEMP:-$(mktemp -d)}"
payload="$tmp/remote-deploy.sh"
trap 'rm -f "$tmp"/remote-deploy*.sh' EXIT
{
  echo '#!/usr/bin/env bash'
  printf 'export MODE=%q ENV_NAME=%q API_PORT=%q AZURE_HOST=%q\n' "$MODE" "$ENV_NAME" "$API_PORT" "$AZURE_HOST"
  if [ "$MODE" = deploy ]; then
    printf 'export TAG=%q PULL_IMAGE=%q REGISTRY_USER=%q REGISTRY_TOKEN=%q\n' \
      "$TAG" "$PULL_IMAGE" "$REGISTRY_USER" "$REGISTRY_TOKEN"
    printf 'export COMPOSE_B64=%q HOOK_B64=%q\n' \
      "$(base64 -w0 deploy/docker-compose.yml)" "$(base64 -w0 deploy/certbot-deploy-hook.sh)"
  fi
  # Key Vault (spec 024, fase 2): sin SECRETS_SOURCE (o con env) todo sigue igual.
  printf 'export SECRETS_SOURCE=%q\n' "${SECRETS_SOURCE:-env}"
  if [ "${SECRETS_SOURCE:-env}" = keyvault ] && [ "$MODE" = deploy ]; then
    printf 'export KV_B64=%q\n' "$(tar -cz -C deploy kv-lib.sh kv-fetch.sh kv-import.sh kv-verify.sh | base64 -w0)"
  fi
  cat deploy/remote-deploy.sh
} >"$payload"
role=data
for vm in $VM_NAMES; do
  this_role=$role
  role=app
  if [ "$MODE" = rollback ]; then
    case " ${ONLY_VMS:-} " in *" $vm "*) ;; *) continue ;; esac
  fi
  vm_payload="$tmp/remote-deploy-$vm.sh"
  { head -n 1 "$payload"; printf 'export ROLE=%q\n' "$this_role"; tail -n +2 "$payload"; } >"$vm_payload"
  out=$(az vm run-command invoke \
    --resource-group "$AZURE_RESOURCE_GROUP" --name "$vm" \
    --command-id RunShellScript --scripts "@$vm_payload" \
    --query 'value[0].message' --output tsv)
  rm -f "$vm_payload"
  printf '%s\n' "$out"
  result=$(printf '%s\n' "$out" | grep -o 'VAIVEN_DEPLOY_RESULT=[a-z_]*' | tail -n 1 | cut -d= -f2)
  echo "Resultado en $vm ($this_role): \`${result:-desconocido}\` (modo $MODE)" >>"${GITHUB_STEP_SUMMARY:-/dev/null}"
  case "$MODE:$result" in
    deploy:deployed) [ -z "${DEPLOYED_FILE:-}" ] || echo "$vm" >>"$DEPLOYED_FILE" ;;
    rollback:rolled_back) ;;
    deploy:rolled_back) echo "::error::La versión $TAG falló en $vm y volvió a la anterior"; exit 1 ;;
    *) echo "::error::El despliegue falló en $vm (resultado: ${result:-sin resultado})"; exit 1 ;;
  esac
done
