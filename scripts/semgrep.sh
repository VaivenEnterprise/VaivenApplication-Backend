#!/usr/bin/env bash
# Ejecuta las reglas de .semgrep/ con la misma imagen (por digest) que el CI.
# Uso: scripts/semgrep.sh   (requiere docker o podman). Falla en severidad ERROR.
set -euo pipefail
IMAGE='docker.io/semgrep/semgrep@sha256:62c5c71d6da15096bdde79035782d30be8b89a6e2b5fb9b3228d37c3316fa9d4' # semgrep 1.100.0
engine=docker; docker info >/dev/null 2>&1 || engine=podman
root=$(pwd)
if command -v cygpath >/dev/null 2>&1; then root=$(cygpath -w "$root"); fi
MSYS_NO_PATHCONV=1 "$engine" run --rm -v "$root:/src:ro" -w /src "$IMAGE" \
  semgrep scan --metrics=off --disable-version-check --config .semgrep/vaiven.yml \
  --severity ERROR --error --exclude vendor --exclude .git .
