#!/usr/bin/env bash
# deploy/kv-fetch.sh — genera el env de la API desde Azure Key Vault (spec 024, fase 2).
# Corre EN LA VM, como root, en cada despliegue o arranque:
#
#   bash kv-fetch.sh <staging|production> [archivo-de-salida]
#
# Obtiene con la identidad administrada de la VM (IMDS -> token -> REST; ver kv-lib.sh)
# todos los secretos habilitados `<entorno>-*` y escribe `VARIABLE=valor` en
# /run/vaiven/<entorno>.env (tmpfs, 600, escritura atómica): el .env no vive en disco.
# `docker compose --env-file` y `env_file` lo leen igual que al .env de siempre
# (el valor es el texto crudo que había a la derecha del «=»).
#
# Falla cerrado: si Key Vault no responde, falta una variable obligatoria o un valor
# tiene saltos de línea, sale con error SIN tocar el archivo anterior. Nunca imprime
# valores: solo nombres y recuentos.
#
# Variables: KEYVAULT_NAME (o /opt/vaiven/ha/keyvault.conf), KV_REQUIRED (lista de
# variables obligatorias; por omisión MONGO_URI MONGO_DB JWT_ACCESS_SECRET REDIS_URL).
set -euo pipefail

DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=deploy/kv-lib.sh
. "$DIR/kv-lib.sh"

ENVNAME=${1:-}
kv_env_check "$ENVNAME"
DEST=${2:-$KV_RUN_DIR/$ENVNAME.env}
REQUIRED=${KV_REQUIRED:-MONGO_URI MONGO_DB JWT_ACCESS_SECRET REDIS_URL}

kv_init
names=$(kv_list "$ENVNAME-")
[ -n "$names" ] || kv_die "no hay secretos $ENVNAME-* en el vault (¿falta la importación?)"

count=0
while IFS= read -r name; do
    kv_get "$name" "$KV_TMP/s/$name.json" || kv_die "el secreto $name desapareció durante la lectura"
    count=$((count + 1))
done <<<"$names"

install -d -m 0700 "$(dirname "$DEST")"
"$KV_PY" -I - "$KV_TMP/s" "$ENVNAME" "$REQUIRED" "$KV_TMP/out.env" <<'PY' || kv_die "no se pudo generar el env"
import json, os, re, sys
d, env, required, out = sys.argv[1], sys.argv[2], sys.argv[3].split(), sys.argv[4]
prefix = env + "-"
lines, seen = [], set()
for fn in sorted(os.listdir(d)):
    name = fn[:-5]
    var = name[len(prefix):].replace("-", "_")
    if not re.fullmatch(r"[A-Z][A-Z0-9_]*", var):
        sys.exit("nombre de secreto inesperado: " + name)
    value = json.load(open(os.path.join(d, fn), encoding="utf-8"))["value"]
    if "\n" in value or "\r" in value:
        sys.exit("el valor de " + var + " tiene saltos de línea: no cabe en un env_file")
    seen.add(var)
    lines.append(var + "=" + value)
missing = [v for v in required if v not in seen]
if missing:
    sys.exit("faltan variables obligatorias en el vault: " + " ".join(missing))
fd = os.open(out, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
with os.fdopen(fd, "w", encoding="utf-8") as f:
    f.write("\n".join(lines) + "\n")
PY
chmod 0600 "$KV_TMP/out.env"
mv -f "$KV_TMP/out.env" "$DEST.new"
mv -f "$DEST.new" "$DEST"
echo "kv-fetch: $count variables de $ENVNAME -> $DEST (600, tmpfs)"
