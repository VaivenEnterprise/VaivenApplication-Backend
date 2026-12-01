#!/usr/bin/env bash
# deploy/kv-import.sh — sube a Azure Key Vault el .env actual de un entorno (spec 024,
# fase 2). Corre EN VM1, como root, UNA vez por entorno (y al cambiar un secreto):
#
#   bash kv-import.sh <staging|production> [--dry-run] [archivo-.env]
#
# Un secreto por variable, con el nombre <entorno>-<VARIABLE con "_" -> "-"> (ver
# kv-lib.sh). El valor es el texto crudo a la derecha del «=», el mismo que lee Compose,
# así que kv-fetch.sh devuelve exactamente lo que había. Se omiten comentarios, líneas
# vacías y variables vacías (la API trata una variable vacía como ausente).
# Idempotente: si el vault ya tiene el mismo valor no crea una versión nueva.
#
# Permiso: escribir secretos exige el rol Key Vault Secrets Officer; la identidad de VM1
# solo lo tiene durante la ventana de importación (keyVaultImportWindow=true en
# infra/ha.bicep; ver docs/seguridad/key-vault-runbook.md). Los secretos no salen de
# VM1: se leen del archivo y viajan por TLS al vault. Nunca imprime valores.
set -euo pipefail

DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=deploy/kv-lib.sh
. "$DIR/kv-lib.sh"

ENVNAME=${1:-}
kv_env_check "$ENVNAME"
shift
DRY=0
SRC=${VAIVEN_DIR:-/opt/vaiven}/$ENVNAME/.env
for a in "$@"; do
    case "$a" in --dry-run) DRY=1 ;; *) SRC=$a ;; esac
done
[ -f "$SRC" ] || kv_die "no existe $SRC"

kv_init
mkdir -m 0700 "$KV_TMP/in"
"$KV_PY" -I - "$SRC" "$ENVNAME" "$KV_TMP/in" <<'PY' || kv_die "no se pudo leer $SRC"
import os, re, sys
src, env, out = sys.argv[1:4]
vars_ = {}
for raw in open(src, encoding="utf-8-sig").read().splitlines():
    line = raw.strip()
    if not line or line.startswith("#") or "=" not in line:
        continue
    key, value = line.split("=", 1)
    key = key.strip()
    if key.startswith("export "):
        key = key[7:].strip()
    if not re.fullmatch(r"[A-Z][A-Z0-9_]*", key):
        sys.exit("nombre de variable no admitido: " + key)
    vars_[key] = value.lstrip()  # la última definición gana, como en Compose
for key, value in vars_.items():
    if value == "":
        continue
    name = env + "-" + key.replace("_", "-")
    fd = os.open(os.path.join(out, name), os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as f:
        f.write(value)
PY

total=$(find "$KV_TMP/in" -type f | wc -l)
[ "$total" -gt 0 ] || kv_die "$SRC no tiene variables con valor"
if [ "$DRY" -eq 1 ]; then
    echo "kv-import (simulacro): $total variables de $SRC irían a $ENVNAME-*:"
    find "$KV_TMP/in" -type f -printf '  %f\n' | sort
    exit 0
fi

new=0 same=0
for f in "$KV_TMP"/in/*; do
    name=$(basename "$f")
    if kv_get "$name" "$KV_TMP/s/$name.json"; then
        if "$KV_PY" -I - "$KV_TMP/s/$name.json" "$f" <<'PY'
import json, sys
current = json.load(open(sys.argv[1], encoding="utf-8"))["value"]
sys.exit(0 if current == open(sys.argv[2], encoding="utf-8").read() else 1)
PY
        then
            same=$((same + 1))
            continue
        fi
    fi
    kv_put "$name" "$f"
    new=$((new + 1))
done
echo "kv-import: $ENVNAME: $new secretos escritos, $same sin cambio (de $total variables)"
echo "Siguiente paso: bash kv-verify.sh $ENVNAME"
