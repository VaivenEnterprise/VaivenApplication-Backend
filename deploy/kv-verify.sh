#!/usr/bin/env bash
# deploy/kv-verify.sh — compara el .env de un entorno con lo que hay en Azure Key Vault
# (spec 024, fase 2). Corre EN LA VM, como root; solo lectura:
#
#   bash kv-verify.sh <staging|production> [archivo-.env]
#
# Para cada variable con valor del .env compara el SHA-256 con el del secreto
# `<entorno>-<VARIABLE>` y marca OK, DIFERENTE o FALTA_EN_KV; además lista los secretos
# del vault que ya no están en el .env (SOLO_EN_KV). Si existe /run/vaiven/<entorno>.env
# (el que genera kv-fetch.sh) comprueba que sea 600, de root, y que su contenido coincida
# con el vault. Sale con 1 si algo no coincide. Nunca imprime valores: solo nombres.
set -euo pipefail

DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=deploy/kv-lib.sh
. "$DIR/kv-lib.sh"

ENVNAME=${1:-}
kv_env_check "$ENVNAME"
SRC=${2:-${VAIVEN_DIR:-/opt/vaiven}/$ENVNAME/.env}
[ -f "$SRC" ] || kv_die "no existe $SRC"
GENERATED=$KV_RUN_DIR/$ENVNAME.env

kv_init
names=$(kv_list "$ENVNAME-")
while IFS= read -r name; do
    [ -n "$name" ] || continue
    kv_get "$name" "$KV_TMP/s/$name.json" || kv_die "el secreto $name desapareció durante la lectura"
done <<<"$names"

"$KV_PY" -I - "$SRC" "$ENVNAME" "$KV_TMP/s" "$GENERATED" <<'PY'
import hashlib, json, os, re, stat, sys
src, env, d, generated = sys.argv[1:5]
h = lambda v: hashlib.sha256(v.encode("utf-8")).hexdigest()

def parse(path):
    out = {}
    for raw in open(path, encoding="utf-8-sig").read().splitlines():
        line = raw.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, value = line.split("=", 1)
        key = key.strip()
        if key.startswith("export "):
            key = key[7:].strip()
        if re.fullmatch(r"[A-Z][A-Z0-9_]*", key):
            out[key] = value.lstrip()
    return {k: v for k, v in out.items() if v != ""}

vault = {}
for fn in os.listdir(d):
    var = fn[:-5][len(env) + 1:].replace("-", "_")
    vault[var] = json.load(open(os.path.join(d, fn), encoding="utf-8"))["value"]

bad = 0
local = parse(src)
for var in sorted(local):
    if var not in vault:
        print("FALTA_EN_KV  " + var); bad += 1
    elif h(local[var]) != h(vault[var]):
        print("DIFERENTE    " + var); bad += 1
    else:
        print("OK           " + var)
for var in sorted(set(vault) - set(local)):
    print("SOLO_EN_KV   " + var + " (no está en " + os.path.basename(src) + ")")
    bad += 1

if os.path.exists(generated):
    st = os.stat(generated)
    if stat.S_IMODE(st.st_mode) != 0o600:
        print("PERMISOS     %s es %o, debe ser 600" % (generated, stat.S_IMODE(st.st_mode))); bad += 1
    # Dueño esperado: root. Solo en las pruebas (KV_ALLOW_INSECURE_TEST=1, que ya
    # exige el simulador) se acepta el uid de quien ejecuta, porque el runner de
    # CI no corre como root.
    want_uid = 0
    if os.environ.get("KV_ALLOW_INSECURE_TEST") == "1" and os.environ.get("KV_TEST_EXPECT_UID", "").isdigit():
        want_uid = int(os.environ["KV_TEST_EXPECT_UID"])
    if hasattr(os, "geteuid") and st.st_uid != want_uid:
        print("DUEÑO        %s no es de root" % generated); bad += 1
    gen = parse(generated)
    if {k: h(v) for k, v in gen.items()} != {k: h(v) for k, v in vault.items()}:
        print("GENERADO     %s no coincide con el vault (ejecuta kv-fetch.sh)" % generated); bad += 1
    else:
        print("GENERADO     %s coincide con el vault" % generated)
else:
    print("GENERADO     %s todavía no existe (lo crea kv-fetch.sh)" % generated)

print("kv-verify: %d variables en el .env, %d secretos en el vault, %d problemas" % (len(local), len(vault), bad))
sys.exit(1 if bad else 0)
PY
