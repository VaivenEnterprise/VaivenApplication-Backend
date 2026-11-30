#!/usr/bin/env bash
# Observa dos lecturas administrativas de la instancia efímera de CI.
set -euo pipefail

[[ $(docker network inspect zapnet --format '{{.Internal}}') == true ]]
[[ $(docker inspect api --format '{{len .NetworkSettings.Networks}}:{{if index .NetworkSettings.Networks "zapnet"}}yes{{end}}') == 1:yes ]]

umask 077
work=$(mktemp -d "$PWD/.zap-admin.XXXXXXXX")
trap 'rm -f -- "$work/openapi.yaml" "$work/zap-report.json"; rmdir -- "$work"' EXIT
# La imagen de ZAP usa un UID distinto del runner y necesita escribir el informe.
chmod 0777 "$work"
mkdir -p zap-work

awk '
  /^paths:$/ { paths=1; print; next }
  /^components:$/ { paths=0; print; next }
  !paths { print; next }
  /^  \/[^ ]*:$/ {
    selected=($0 ~ /^  \/api\/v1\/admin\/(incidents|reports):$/)
    if (selected) selectedPaths++
  }
  selected && /^    (get|head|options|post|put|patch|delete|trace):$/ {
    # Si se agrega una escritura a estas rutas, hay que revisar el alcance.
    if ($1 != "get:") { invalid=1; exit }
    operations++
  }
  selected { print }
  END { if (invalid || selectedPaths != 2 || operations != 2) exit 1 }
' internal/adapter/http/docs/openapi.yaml > "$work/openapi.yaml"
chmod 0644 "$work/openapi.yaml"

email="zap-admin-$(openssl rand -hex 6)@example.com"
password=$(openssl rand -hex 24)
printf '%s\n%s\n' "$email" "$password" | docker exec -i api /admin create-admin >/dev/null
body=$(printf '{"email":"%s","password":"%s"}' "$email" "$password")
if ! response=$(docker run --rm --network zapnet busybox:1.37 wget -qO- \
  --header='Content-Type: application/json' --post-data="$body" http://api:8080/api/v1/auth/login); then
  echo 'Falló la sesión administrativa de prueba' >&2
  exit 1
fi
token=$(jq -er '.tokens.accessToken | strings | select(length > 0)' <<< "$response")
printf '::add-mask::%s\n' "$token"
unset email password body response

start=$(date -u +%Y-%m-%dT%H:%M:%SZ)
docker run --rm --network zapnet -v "$work:/zap/wrk:rw" \
  -e ZAP_AUTH_HEADER=Authorization \
  -e "ZAP_AUTH_HEADER_VALUE=Bearer $token" \
  -e ZAP_AUTH_HEADER_SITE=api \
  "${ZAP_IMAGE:?falta la imagen fijada de ZAP}" \
  zap-api-scan.py -S -t /zap/wrk/openapi.yaml -f openapi -O http://api:8080 \
  -J zap-report.json -I
unset token

node scripts/zap-gate.mjs "$work/zap-report.json" .zap/exceptions.json
logs=$(docker logs --since "$start" api 2>&1)
for route in /api/v1/admin/incidents /api/v1/admin/reports; do
  if ! grep -Fq "method=GET path=$route status=200 " <<< "$logs"; then
    printf 'ZAP no obtuvo 200 en GET %s\n' "$route" >&2
    exit 1
  fi
  printf 'GET %s 200\n' "$route"
done > zap-work/admin-coverage.txt
cat zap-work/admin-coverage.txt
