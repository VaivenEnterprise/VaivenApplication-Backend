#!/usr/bin/env bash
# scripts/restore.sh — restaura un respaldo cifrado de scripts/backup.sh y
# comprueba colecciones y conteos (spec 013, T006; CA-04). En la VM, como root:
#
#   bash restore.sh <ruta.enc | cloudinary:<public_id>> [--db vaiven_restore_check] [--keep]
#
# - Restaura SIEMPRE en el MongoDB de staging y en una base de comprobación
#   (por omisión vaiven_restore_check): nunca pisa vaiven_staging ni toca
#   producción. El nombre de la base debe empezar por vaiven_restore_.
# - cloudinary:<public_id> descarga la copia de fuera de la VM (y su
#   .counts.json) con las credenciales de staging (misma cuenta).
# - Compara cada colección con <archivo>.counts.json y sale con 1 si difiere.
# - --trusted-checksums exige dos SHA-256 de referencia, uno por línea: archivo
#   cifrado y manifiesto, en ese orden. Guardarlos por separado de la copia.
# - Sin --keep, borra la base de comprobación al terminar.
# La recuperación real de producción (desastre) está en docs/respaldos.md §4.
#
# --into <production|staging> (migración a una VM nueva y VACÍA,
# docs/migracion-cuenta-nueva.md §5): restaura en la base REAL del entorno
# (vaiven_prod o vaiven_staging) en lugar de vaiven_restore_*. Medidas:
#   - el respaldo debe ser de esa misma base (vaiven_prod -> production);
#   - la base destino debe estar VACÍA (0 documentos); si no, se aborta: nunca se
#     pisa ni se mezcla con datos existentes, y no se usa --drop;
#   - la base restaurada nunca se borra y se comparan los conteos como siempre;
#   - la contraseña root sale del archivo de datos del entorno (data.env o base/.env).
#   Los permisos y el usuario de la aplicación los crea provision-data.sh / init-env.sh
#   antes; este script solo restaura los datos.
set -euo pipefail

VAIVEN_DIR=${VAIVEN_DIR:-/opt/vaiven}
DOCKER=${DOCKER:-docker}
C=${MONGO_CONTAINER:-base-mongo-1}

die() { echo "restore: $*" >&2; exit 1; }
getv() { grep -m1 "^$1=" "$2" | cut -d= -f2- || true; }

[ $# -ge 1 ] || die "uso: $0 <ruta.enc | cloudinary:<public_id>> [--db vaiven_restore_x] [--keep] [--trusted-checksums archivo]"
SRC=$1; shift
DST=vaiven_restore_check
KEEPDB=false
INTO=
TRUSTED_CHECKSUMS=
while [ $# -gt 0 ]; do
    case "$1" in
        --db) DST=${2:-}; shift 2 ;;
        --keep) KEEPDB=true; shift ;;
        --into) INTO=${2:-}; shift 2 ;;
        --trusted-checksums)
            [ -n "${2:-}" ] && [ -f "$2" ] && [ -r "$2" ] || die "falta el archivo de huellas de referencia"
            TRUSTED_CHECKSUMS=$2; shift 2 ;;
        *) die "opción desconocida: $1" ;;
    esac
done
PWFILE=$VAIVEN_DIR/base/.env
CREDENV=staging
case "$INTO" in
    "") ;;
    production) C=${MONGO_CONTAINER:-vaiven-production-data-mongo-1} DST=vaiven_prod PWFILE=$VAIVEN_DIR/production/data.env CREDENV=production KEEPDB=true ;;
    staging) DST=vaiven_staging KEEPDB=true ;;
    *) die "--into debe ser production o staging" ;;
esac
if [ -z "$INTO" ]; then
    case "$DST" in vaiven_restore_*) ;; *) die "la base destino debe empezar por vaiven_restore_ (no se pisa staging ni producción; para una VM nueva y vacía usa --into)" ;; esac
fi
case "$DST" in *[!a-z0-9_]*) die "nombre de base inválido: $DST" ;; esac

KEY=$VAIVEN_DIR/backup/backup.key
[ -s "$KEY" ] || die "falta la frase $KEY"
ROOTPW=$(getv MONGO_ROOT_PASSWORD "$PWFILE")
[ -n "$ROOTPW" ] || die "no se encontró MONGO_ROOT_PASSWORD en $PWFILE"

umask 077
TMP=$(mktemp -d)
CONFIG_WRITTEN=false
cleanup() {
    rm -rf "$TMP"
    if $CONFIG_WRITTEN; then
        "$DOCKER" exec "$C" rm -f /tmp/vaiven-restore.yml >/dev/null 2>&1 || true
    fi
}
trap cleanup EXIT

case "$SRC" in
    cloudinary:*)
        ENVF=$VAIVEN_DIR/$CREDENV/.env
        CN=$(getv CLOUDINARY_CLOUD_NAME "$ENVF"); AK=$(getv CLOUDINARY_API_KEY "$ENVF"); SEC=$(getv CLOUDINARY_API_SECRET "$ENVF")
        [ -n "$CN" ] && [ -n "$AK" ] && [ -n "$SEC" ] || die "faltan credenciales de Cloudinary en $ENVF"
        pid=${SRC#cloudinary:}
        F=$TMP/$(basename "$pid")
        for p in "$pid" "$pid.counts.json"; do
            ts=$(date +%s)
            sig=$(printf 'public_id=%s&timestamp=%s&type=authenticated%s' "$p" "$ts" "$SEC" | sha1sum | cut -d' ' -f1)
            out=$TMP/$(basename "$p")
            code=$(curl -sS -G -o "$out" -w '%{http_code}' --max-time 300 \
                --data-urlencode "public_id=$p" --data-urlencode "timestamp=$ts" \
                --data-urlencode "type=authenticated" --data-urlencode "api_key=$AK" \
                --data-urlencode "signature=$sig" \
                "https://api.cloudinary.com/v1_1/$CN/raw/download")
            [ "$code" = 200 ] || die "no se pudo descargar $(basename "$p") de Cloudinary (HTTP $code)"
        done
        echo "descargado de fuera de la VM: $(basename "$pid")"
        ;;
    *)
        F=$SRC
        [ -f "$F" ] || die "no existe $F"
        if [ -f "$F.sha256" ]; then
            [ "$(sha256sum "$F" | cut -d' ' -f1)" = "$(cat "$F.sha256")" ] || die "el sha256 de $F no coincide"
            echo "sha256 verificado"
        fi
        ;;
esac
[ -f "$F.counts.json" ] || die "falta $F.counts.json"
if [ -n "$TRUSTED_CHECKSUMS" ]; then
    mapfile -t expected <"$TRUSTED_CHECKSUMS"
    [ "${#expected[@]}" -eq 2 ] || die "se requieren dos huellas de referencia"
    [[ ${expected[0]} =~ ^[a-f0-9]{64}$ && ${expected[1]} =~ ^[a-f0-9]{64}$ ]] || die "huella de referencia inválida"
    archive_sum=$(sha256sum <"$F")
    manifest_sum=$(sha256sum <"$F.counts.json")
    [ "${archive_sum%% *}" = "${expected[0]}" ] || die "el SHA-256 de referencia del respaldo no coincide"
    [ "${manifest_sum%% *}" = "${expected[1]}" ] || die "el SHA-256 de referencia del manifiesto no coincide"
    echo "huellas de referencia verificadas"
fi
MANIFEST=$(cat "$F.counts.json")
SRCDB=$(printf '%s' "$MANIFEST" | sed -n 's/.*"db":"\([a-z0-9_]*\)".*/\1/p')
[ -n "$SRCDB" ] || die "no se pudo leer la base de origen del manifiesto"

# TLS interno (spec 024): ver scripts/backup.sh.
TLSQ=""
if "$DOCKER" exec "$C" test -f /etc/mongo/tls/ca.crt; then TLSQ="&tls=true&tlsCAFile=/etc/mongo/tls/ca.crt"; fi
CONFIG_WRITTEN=true
printf 'uri: "mongodb://root@localhost:27017/?authSource=admin&directConnection=true%s"
password: "%s"
' "$TLSQ" "$ROOTPW" |
    "$DOCKER" exec -i "$C" sh -c 'umask 077; cat >/tmp/vaiven-restore.yml'

DROP_FLAG=--drop
if [ -n "$INTO" ]; then
    DROP_FLAG=
    # El respaldo debe ser de la base de ese entorno y el destino debe estar vacío.
    [ "$SRCDB" = "$DST" ] || die "el respaldo es de $SRCDB y --into $INTO restaura $DST: no coinciden"
    existing=$("$DOCKER" exec -e MP="$ROOTPW" -e DST="$DST" -e TLSQ="$TLSQ" "$C" mongosh --quiet --nodb --eval \
        'const d = connect("mongodb://root:" + process.env.MP + "@localhost:27017/admin?directConnection=true" + process.env.TLSQ).getSiblingDB(process.env.DST);
         let n = 0; d.getCollectionNames().forEach((c) => { n += d.getCollection(c).countDocuments({}); }); print(n);')
    [ "$existing" = 0 ] || die "$DST no está vacía ($existing documentos): no se restaura sobre datos existentes"
fi

# shellcheck disable=SC2086 # DROP_FLAG vacío no debe pasar un argumento
openssl enc -d -aes-256-cbc -pbkdf2 -iter 200000 -pass "file:$KEY" -in "$F" |
    "$DOCKER" exec -i "$C" mongorestore --quiet --config /tmp/vaiven-restore.yml --archive --gzip \
        --nsFrom "$SRCDB.*" --nsTo "$DST.*" $DROP_FLAG ||
    die "falló la restauración"
echo "restaurado $SRCDB -> $DST (MongoDB de ${INTO:-staging})"

CHECK_JS='const d = connect("mongodb://root:" + process.env.MP + "@localhost:27017/admin?directConnection=true" + process.env.TLSQ).getSiblingDB(process.env.DST);
const want = JSON.parse(process.env.M).counts;
const got = {};
d.getCollectionNames().forEach((c) => { got[c] = d.getCollection(c).countDocuments({}); });
let bad = 0;
new Set([...Object.keys(want), ...Object.keys(got)]).forEach((c) => {
  const ok = want[c] === got[c];
  if (!ok) bad++;
  print((ok ? "OK        " : "DIFERENTE ") + c + ": respaldo " + want[c] + ", restaurado " + got[c]);
});
print("resumen: " + Object.keys(want).length + " colecciones en el respaldo, " + bad + " diferencias");
if (process.env.DROP === "si") { d.dropDatabase(); print("base " + process.env.DST + " borrada"); }
if (bad !== 0) { throw new Error("hay diferencias"); }'
set +e
"$DOCKER" exec -e MP="$ROOTPW" -e DST="$DST" -e TLSQ="$TLSQ" -e M="$MANIFEST" -e DROP="$($KEEPDB && echo no || echo si)" "$C"     mongosh --quiet --nodb --eval "$CHECK_JS"
rc=$?
set -e
[ $rc -eq 0 ] && echo "RESTORE_RESULT=ok" || { echo "RESTORE_RESULT=diferencias"; exit 1; }
