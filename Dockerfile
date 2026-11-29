# =============================================================================
# Dockerfile — imagen de la API de VAIVÉN (spec 002, T019; plan P-09; Art. VI)
# Multietapa: compila un binario estático con Go y lo copia a distroless,
# sin shell ni gestor de paquetes, ejecutándose como usuario no root.
#
#   docker build --build-arg APP_VERSION=$(git rev-parse --short HEAD) -t vaiven-api .
#
# La arquitectura destino sale de TARGETOS/TARGETARCH (amd64 en B2ats_v2; arm64 en
# las VMs Ampere B*ps_v2 de la cuenta nueva). La compilación corre siempre en la
# plataforma del runner (BUILDPLATFORM) y Go compila de forma cruzada, sin QEMU:
#   docker build --platform linux/arm64 .   # imagen final arm64
# =============================================================================

# Imágenes base fijadas por DIGEST del índice multiplataforma (spec 018, C-03):
# la etiqueta es informativa y el digest manda. Dependabot (ecosistema docker)
# propone las actualizaciones. La versión de Go debe coincidir con la línea
# `toolchain` de go.mod.

# --- Etapa 1: compilación ---------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:1.26.11@sha256:957952ae74dc010608717144399a59a2c6e82ea03d63be1c7ff6577c5a135f93 AS build
WORKDIR /src

# Dependencias primero, para aprovechar la caché de capas.
COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal

ARG APP_VERSION=dev
# Versión semántica opcional (X.Y.Z); vacía en las compilaciones por commit.
ARG APP_SEMVER=
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags "-s -w -X main.version=${APP_VERSION} -X main.semver=${APP_SEMVER}" \
    -o /out/api ./cmd/api

# Utilidades de administración (check-services, indexes, seed, create-admin;
# spec 012 T009). Viajan en la misma imagen porque MongoDB y Redis no publican
# puertos (Art. XIV.4) y la VM no tiene SSH: se corren en un contenedor de un
# solo uso con `--entrypoint /admin` en la red del entorno (docs/despliegue.md
# §3). La API no las usa; el ENTRYPOINT sigue siendo /api.
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags "-s -w" \
    -o /out/admin ./cmd/admin
# Túnel TLS mutuo del piloto de dos VMs (spec 018): solo biblioteca estándar.
# Viaja en la imagen firmada para heredar Trivy, el SBOM y la firma. La API no
# lo usa; se ejecuta con `--entrypoint /tlstunnel`.
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags "-s -w" \
    -o /out/tlstunnel ./cmd/tlstunnel

# --- Etapa 2: ejecución -----------------------------------------------------
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/api /api
COPY --from=build /out/admin /admin
COPY --from=build /out/tlstunnel /tlstunnel
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/api"]
