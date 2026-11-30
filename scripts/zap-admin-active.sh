#!/usr/bin/env bash
# Escaneo ACTIVO con la persona ADMIN sintetica de la instancia efimera de CI
# (SPEC-20 T053). Cubre las 6 operaciones /admin/* del contrato. Solo corre en
# la red Docker interna sin salida (zapnet) con datos sinteticos: nunca contra
# staging ni produccion. Complementa a zap-admin-passive.sh (2 lecturas, -S).
set -euo pipefail

[[ $(docker network inspect zapnet --format '{{.Internal}}') == true ]]
[[ $(docker inspect api --format '{{len .NetworkSettings.Networks}}:{{if index .NetworkSettings.Networks "zapnet"}}yes{{end}}') == 1:yes ]]

umask 077
work=$(mktemp -d "$PWD/.zap-admin-active.XXXXXXXX")
trap 'rm -f -- "$work/openapi.yaml" "$work/api-rules.tsv" "$work/zap-report.json" "$work/zap-report.html"; rmdir -- "$work"' EXIT
chmod 0777 "$work"
mkdir -p zap-work

# Copia del contrato con solo las rutas /api/v1/admin/*: deben ser exactamente 6
# operaciones (si cambia el contrato, hay que revisar el alcance).
awk '
  /^paths:$/ { paths=1; print; next }
  /^components:$/ { paths=0; print; next }
  !paths { print; next }
  /^  \/[^ ]*:$/ {
    selected=($0 ~ /^  \/api\/v1\/admin\//)
    if (selected) selectedPaths++
  }
  selected && /^    (get|head|options|post|put|patch|delete|trace):$/ { operations++ }
  selected { print }
  END { if (selectedPaths != 6 || operations != 6) { print "se esperaban 6 rutas y 6 operaciones admin; hay " selectedPaths "/" operations > "/dev/stderr"; exit 1 } }
' internal/adapter/http/docs/openapi.yaml > "$work/openapi.yaml"
chmod 0644 "$work/openapi.yaml"
cp .zap/api-rules.tsv "$work/api-rules.tsv"
chmod 0644 "$work/api-rules.tsv"

# Persona admin sintetica (correo y contrasena aleatorios por ejecucion).
email="zap-admin-$(openssl rand -hex 6)@example.com"
password=$(openssl rand -hex 24)
printf '%s\n%s\n' "$email" "$password" | docker exec -i api /admin create-admin >/dev/null
body=$(printf '{"email":"%s","password":"%s"}' "$email" "$password")
if ! response=$(docker run --rm --network zapnet busybox:1.37 wget -qO- \
  --header='Content-Type: application/json' --post-data="$body" http://api:8080/api/v1/auth/login); then
  echo 'Fallo la sesion administrativa de prueba' >&2
  exit 1
fi
token=$(jq -er '.tokens.accessToken | strings | select(length > 0)' <<< "$response")
printf '::add-mask::%s\n' "$token"
unset email password body response

start=$(date -u +%Y-%m-%dT%H:%M:%SZ)
# Sin -S: analisis activo. -I: la puerta de abajo decide.
docker run --rm --network zapnet -v "$work:/zap/wrk:rw" \
  -e ZAP_AUTH_HEADER=Authorization \
  -e "ZAP_AUTH_HEADER_VALUE=Bearer $token" \
  -e ZAP_AUTH_HEADER_SITE=api \
  "${ZAP_IMAGE:?falta la imagen fijada de ZAP}" \
  zap-api-scan.py -t /zap/wrk/openapi.yaml -f openapi -O http://api:8080 \
  -c api-rules.tsv -J zap-report.json -I || true
unset token
[[ -s "$work/zap-report.json" ]] || { echo 'ZAP no genero informe' >&2; exit 1; }

node scripts/zap-gate.mjs "$work/zap-report.json" .zap/exceptions.json

# Cobertura: las 6 operaciones admin alcanzadas con la sesion admin aceptada
# (cualquier estado distinto de 401/403: 200/201/204 o 400/404/409/422 por ids
# sinteticos inexistentes prueban que paso la autorizacion).
docker logs --since "$start" api 2>&1 \
  | grep -E 'method=(GET|POST) path=/api/v1/admin/' \
  | grep -vE 'status=(401|403) ' \
  | sed -E 's/.*method=([A-Z]+) path=([^ ?]+).*/\1 \2/' \
  | sed -E 's#/(incidents|users|reports)/[^/ ]+#/\1/{id}#' | sort | uniq -c > zap-work/admin-active-coverage.txt
cat zap-work/admin-active-coverage.txt
missing=0
for op in 'GET /api/v1/admin/incidents' 'POST /api/v1/admin/incidents/{id}/notes' 'POST /api/v1/admin/incidents/{id}/close' \
          'POST /api/v1/admin/users/{id}/sanctions' 'GET /api/v1/admin/reports' 'POST /api/v1/admin/reports/{id}/resolve'; do
  if ! grep -Fq " $op" zap-work/admin-active-coverage.txt; then
    echo "::error::el escaneo admin activo no alcanzo: $op" >&2
    missing=1
  fi
done
[ "$missing" -eq 0 ] || exit 1
echo "Cobertura admin activa: 6 de 6 operaciones"
