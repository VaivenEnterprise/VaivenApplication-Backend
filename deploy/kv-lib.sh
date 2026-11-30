#!/usr/bin/env bash
# deploy/kv-lib.sh — funciones comunes de Key Vault (spec 024, fase 2). Se carga con
# `. kv-lib.sh`; no se ejecuta solo. Lo usan kv-fetch.sh, kv-import.sh y kv-verify.sh.
#
# Cómo se llega al vault (sin llaves ni secretos en la VM):
#   1. IMDS (http://169.254.169.254, solo desde la VM) entrega un token de la
#      identidad administrada de la VM para https://vault.azure.net.
#   2. Con ese token se llama a la API REST del vault: https://<vault>.vault.azure.net.
# El nombre del vault (no es secreto) sale de KEYVAULT_NAME o de la línea
# KEYVAULT_NAME=... de /opt/vaiven/ha/keyvault.conf.
#
# Reglas de seguridad de estas funciones:
#   - el token y los valores nunca van en argv (visible con `ps`): el token viaja en un
#     archivo de cabecera (`curl -H @archivo`) y los valores en archivos JSON, todos en
#     un directorio temporal 0700 dentro de tmpfs (/run/vaiven) que se borra al salir;
#   - nada se imprime salvo nombres de secretos y recuentos;
#   - solo para pruebas locales (KV_ALLOW_INSECURE_TEST=1) se aceptan las URL de IMDS y
#     del vault de KV_TEST_IMDS_URL y KV_TEST_VAULT_URL; sin esa variable se ignoran.
#
# Convención de nombres de secretos: <entorno>-<VARIABLE con "_" cambiado por "-">,
# p. ej. staging-JWT-ACCESS-SECRET (Key Vault solo admite letras, dígitos y guiones;
# los nombres de variable no llevan guiones, así que la conversión es reversible).

KV_API_VERSION=7.4
KV_RUN_DIR=${VAIVEN_RUN_DIR:-/run/vaiven}
KV_PY=${KV_PYTHON:-python3}

kv_die() { echo "kv: $*" >&2; exit 1; }

kv_env_check() {
    case "${1:-}" in staging | production) ;; *) kv_die "el entorno debe ser staging o production" ;; esac
}

# kv_init: resuelve el vault, crea el directorio temporal y obtiene el token.
kv_init() {
    command -v curl >/dev/null || kv_die "falta curl"
    command -v "$KV_PY" >/dev/null || kv_die "falta $KV_PY (python3)"
    local name=${KEYVAULT_NAME:-} conf=${KEYVAULT_CONF:-/opt/vaiven/ha/keyvault.conf}
    if [ -z "$name" ] && [ -f "$conf" ]; then
        name=$(grep -m1 '^KEYVAULT_NAME=' "$conf" | cut -d= -f2- || true)
    fi
    case "$name" in "" | *[!a-zA-Z0-9-]*) kv_die "falta KEYVAULT_NAME (variable o $conf)" ;; esac
    KV_BASE="https://$name.vault.azure.net"
    KV_IMDS="http://169.254.169.254/metadata/identity/oauth2/token"
    if [ "${KV_ALLOW_INSECURE_TEST:-}" = 1 ]; then
        KV_BASE=${KV_TEST_VAULT_URL:-$KV_BASE}
        KV_IMDS=${KV_TEST_IMDS_URL:-$KV_IMDS}
    fi
    umask 077
    install -d -m 0700 "$KV_RUN_DIR"
    KV_TMP=$(mktemp -d "$KV_RUN_DIR/kv.XXXXXX")
    # shellcheck disable=SC2064
    trap "rm -rf '$KV_TMP'" EXIT
    mkdir -m 0700 "$KV_TMP/s"
    curl -fsS --max-time 10 --retry 4 --retry-delay 1 --retry-all-errors \
        -H "Metadata:true" -o "$KV_TMP/imds.json" \
        "$KV_IMDS?api-version=2018-02-01&resource=https%3A%2F%2Fvault.azure.net" ||
        kv_die "IMDS no entregó el token (¿la VM tiene identidad administrada?)"
    "$KV_PY" -I - "$KV_TMP/imds.json" "$KV_TMP/auth" <<'PY' || kv_die "respuesta de IMDS inválida"
import json, os, sys
src, dst = sys.argv[1], sys.argv[2]
tok = json.load(open(src))["access_token"]
fd = os.open(dst, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
with os.fdopen(fd, "w") as f:
    f.write("Authorization: Bearer " + tok + "\n")
PY
    rm -f "$KV_TMP/imds.json"
}

# kv_http <GET|PUT> <ruta> <salida> [archivo-cuerpo]: imprime el código HTTP, deja la
# respuesta en <salida>. No falla por códigos HTTP (el llamador decide), sí por la red.
kv_http() {
    local method=$1 path=$2 out=$3 body=${4:-}
    local args=(-sS --max-time 20 --retry 3 --retry-all-errors -X "$method" -H "@$KV_TMP/auth" -o "$out" -w '%{http_code}')
    if [ -n "$body" ]; then args+=(-H "Content-Type: application/json" --data-binary "@$body"); fi
    curl "${args[@]}" "$KV_BASE$path" || kv_die "no se pudo llamar a Key Vault ($method ${path%%\?*})"
}

# kv_list <prefijo>: nombres de los secretos habilitados que empiezan con el prefijo,
# uno por línea y ordenados (sigue la paginación).
kv_list() {
    local prefix=$1 path="/secrets?api-version=$KV_API_VERSION&maxresults=25" code
    : >"$KV_TMP/names"
    while [ -n "$path" ]; do
        code=$(kv_http GET "$path" "$KV_TMP/page.json")
        [ "$code" = 200 ] || kv_die "listar secretos: HTTP $code"
        path=$("$KV_PY" -I - "$KV_TMP/page.json" "$prefix" "$KV_BASE" "$KV_TMP/names" <<'PY'
import json, sys
page = json.load(open(sys.argv[1]))
prefix, base, names = sys.argv[2], sys.argv[3], sys.argv[4]
with open(names, "a") as out:
    for item in page.get("value", []):
        name = item["id"].rsplit("/", 1)[-1]
        if name.startswith(prefix) and item.get("attributes", {}).get("enabled", True):
            out.write(name + chr(10))
nxt = page.get("nextLink") or ""
sys.stdout.write(nxt[len(base):] if nxt.startswith(base) else "")
PY
        ) || kv_die "respuesta de la lista inválida"
    done
    sort -u "$KV_TMP/names"
    rm -f "$KV_TMP/names"
}

# kv_get <nombre> <salida.json>: 0 si existe, 1 si no (404); otro código = error.
kv_get() {
    local code
    code=$(kv_http GET "/secrets/$1?api-version=$KV_API_VERSION" "$2")
    case "$code" in 200) return 0 ;; 404) return 1 ;; *) kv_die "leer $1: HTTP $code" ;; esac
}

# kv_put <nombre> <archivo-con-el-valor>: crea una versión nueva del secreto. El valor
# se lee de un archivo y viaja en el cuerpo, nunca en argv.
kv_put() {
    local name=$1 valuefile=$2 code
    "$KV_PY" -I - "$valuefile" "$KV_TMP/put.json" <<'PY' || kv_die "no se pudo preparar $name"
import json, sys
value = open(sys.argv[1], encoding="utf-8").read()
json.dump({"value": value, "contentType": "text/plain", "attributes": {"enabled": True}}, open(sys.argv[2], "w"))
PY
    code=$(kv_http PUT "/secrets/$name?api-version=$KV_API_VERSION" "$KV_TMP/put.out" "$KV_TMP/put.json")
    rm -f "$KV_TMP/put.json" "$KV_TMP/put.out"
    [ "$code" = 200 ] || kv_die "escribir $name: HTTP $code (¿falta el rol Secrets Officer?)"
}

# Conversión nombre de variable <-> nombre de secreto.
kv_secret_name() { local env=$1 var=$2; printf '%s-%s' "$env" "${var//_/-}"; }
