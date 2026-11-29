#!/usr/bin/env bash
# Pruebas de mutación con gremlins (spec 017, T010; ampliado en la spec 016,
# T009).
#
# Uso:   scripts/mutation.sh [directorio...]
# Por defecto: internal/domain internal/usecase internal/platform/security y
# el domain y el usecase de cada módulo (internal/*/domain, internal/*/usecase)
#
# Recorre cada paquete Go (subpaquetes incluidos) de los directorios dados,
# ejecuta `gremlins unleash`, comprueba los umbrales y deja en $MUTATION_OUT:
#   <paquete>.json  reporte de gremlins (legible por máquina)
#   <paquete>.log   salida completa de gremlins
#   summary.md      tabla en Markdown con eficacia y cobertura de mutantes
#
# Variables opcionales:
#   MUTATION_EFFICACY  umbral de eficacia en % (KILLED / (KILLED + LIVED)); 75
#   MUTATION_MCOVER    umbral de cobertura de mutantes en %; 70
#   MUTATION_TIMEOUT_COEFFICIENT  multiplicador del tiempo de cada prueba; 5
#   MUTATION_TIMEOUT_OVERRIDES  "paquete=coeficiente ..." para paquetes cuyas
#                      pruebas son tan rápidas que compilar cada mutante
#                      supera 5 veces el tiempo base; por defecto
#                      internal/reco/domain/model=30 (spec 018, T031)
#   MUTATION_OUT       carpeta de reportes; reports/mutation
#   GREMLINS           ruta del binario; gremlins
#
# Los directorios que no existen o los paquetes sin mutantes se informan y no
# fallan. Sale con 1 si algún paquete no alcanza un umbral.
set -euo pipefail

efficacy=${MUTATION_EFFICACY:-75}
mcover=${MUTATION_MCOVER:-70}
timeout_coefficient=${MUTATION_TIMEOUT_COEFFICIENT:-5}
# Spec 018, T031: en internal/reco/domain/model las pruebas tardan ~0,1 s, así
# que con el coeficiente 5 el tiempo límite (<1 s) es menor que compilar y
# enlazar cada mutante: los 147 agotaban el tiempo y la eficacia salía 0 %.
# Con 30 se eliminan 126 de 147 (85,7 %) sin mutantes agotados.
overrides=${MUTATION_TIMEOUT_OVERRIDES-internal/reco/domain/model=30}
out=${MUTATION_OUT:-reports/mutation}
gremlins=${GREMLINS:-gremlins}

for entry in $overrides; do
  [[ $entry =~ ^[^=]+=[0-9]+$ ]] || { echo "MUTATION_TIMEOUT_OVERRIDES no válido: '$entry'" >&2; exit 2; }
done
for value in "$efficacy" "$mcover" "$timeout_coefficient"; do
  [[ $value =~ ^[0-9]+([.][0-9]+)?$ ]] || { echo "Valor numérico no válido: '$value'" >&2; exit 2; }
done

if [[ $# -gt 0 ]]; then
  targets=("$@")
else
  targets=(internal/domain internal/usecase internal/platform/security)
  # Spec 016, T009 (CA-05): todos los domain y usecase de módulo.
  for dir in internal/*/domain internal/*/usecase; do
    [[ -d $dir ]] && targets+=("$dir")
  done
fi

command -v go >/dev/null || { echo "Falta go." >&2; exit 2; }
command -v "$gremlins" >/dev/null || {
  echo "Falta gremlins: go install github.com/go-gremlins/gremlins/cmd/gremlins@v0.6.0" >&2
  exit 2
}

mkdir -p "$out"
summary=$out/summary.md
module=$(go list -m)

# coefficient_for <paquete>: coeficiente de tiempo del paquete (override o general).
coefficient_for() {
  local entry
  for entry in $overrides; do
    if [[ ${entry%%=*} == "$1" ]]; then
      echo "${entry#*=}"
      return
    fi
  done
  echo "$timeout_coefficient"
}

# json_number <campo> <archivo>: número de un campo de primer nivel del JSON
# compacto de gremlins (sin depender de jq).
json_number() {
  sed -nE 's/.*"'"$1"'":([0-9.]+).*/\1/p' "$2" | head -n 1
}

{
  echo "## Pruebas de mutación (gremlins)"
  echo
  echo "Umbrales: eficacia >= ${efficacy} %, cobertura de mutantes >= ${mcover} %."
  echo
  echo "| Paquete | Eliminados | Vivos | Sin cubrir | Tiempo agotado | Eficacia | Cobertura | Resultado |"
  echo "|---|---:|---:|---:|---:|---:|---:|---|"
} >"$summary"

failed=0
for target in "${targets[@]}"; do
  target=${target%/}
  if [[ ! -d $target ]]; then
    echo "| \`$target\` | | | | | | | omitido: no existe |" >>"$summary"
    echo "Omitido $target: el directorio no existe."
    continue
  fi
  while IFS= read -r pkg; do
    rel=${pkg#"$module"/}
    name=${rel//\//_}
    report=$out/$name.json
    log=$out/$name.log
    echo "== $rel"
    rm -f "$report"
    status=0
    "$gremlins" unleash "./$rel" \
      --output "$report" \
      --timeout-coefficient "$(coefficient_for "$rel")" >"$log" 2>&1 || status=$?
    grep -v '^ *KILLED' "$log" | tail -n 8 || true

    if [[ ! -s $report ]]; then
      if [[ $status -eq 0 ]]; then
        echo "| \`$rel\` | | | | | | | sin mutantes |" >>"$summary"
      else
        echo "| \`$rel\` | | | | | | | error (código $status, ver log) |" >>"$summary"
        failed=1
      fi
      continue
    fi

    # gremlins v0.6.0 ignora --threshold-* en la línea de comandos (sale con 0
    # aunque no se cumplan), así que los umbrales se comprueban aquí.
    got_efficacy=$(json_number test_efficacy "$report")
    got_mcover=$(json_number mutations_coverage "$report")
    result="aprobado"
    killed=$(json_number mutants_killed "$report")
    lived=$(json_number mutants_lived "$report")
    # grep sale con 1 si no hay ninguno; con pipefail y set -e hay que tolerarlo.
    timed_out=$( (grep -o '"status":"TIMED OUT"' "$report" || true) | wc -l | tr -d ' ')
    if [[ $status -ne 0 ]]; then
      result="**error de gremlins (código $status)**"
      failed=1
    elif [[ $(( ${killed:-0} + ${lived:-0} )) -eq 0 && $timed_out -gt 0 ]]; then
      # Todos los mutantes agotaron el tiempo: no hay señal a favor ni en
      # contra. Es un fallo de medición, no una eficacia real del 0 %.
      result="**sin señal: todos los mutantes agotaron el tiempo (subir el coeficiente en MUTATION_TIMEOUT_OVERRIDES)**"
      echo "SIN SEÑAL en $rel: $timed_out mutantes agotaron el tiempo y ninguno fue eliminado ni sobrevivió." >&2
      failed=1
    elif ! awk -v e="${got_efficacy:-0}" -v m="${got_mcover:-0}" -v te="$efficacy" -v tm="$mcover" \
      'BEGIN { exit !(e + 0 >= te + 0 && m + 0 >= tm + 0) }'; then
      result="**no alcanza el umbral**"
      failed=1
    fi
    # shellcheck disable=SC2016 # las comillas invertidas son Markdown literal
    printf '| `%s` | %s | %s | %s | %s | %.1f %% | %.1f %% | %s |\n' "$rel" \
      "${killed:-0}" "${lived:-0}" \
      "$(json_number mutants_not_covered "$report")" \
      "$timed_out" \
      "${got_efficacy:-0}" "${got_mcover:-0}" "$result" >>"$summary"
  done < <(go list "./$target/...")
done

echo
cat "$summary"
exit "$failed"
