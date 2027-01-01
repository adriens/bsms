# Image de bsms (usage principal : bsms serve sous Podman/Quadlet).
#
#   podman build -t docker.io/rastadidi/bsms:latest --build-arg VERSION=$(git describe --tags) .
#   podman build --platform linux/amd64,linux/arm64,linux/arm/v7 \
#     --manifest docker.io/rastadidi/bsms:latest .
#
# Le binaire est statique (CGO_ENABLED=0, SQLite en Go pur) : l'image
# d'exécution est distroless/static, sans shell ni gestionnaire de paquets,
# avec certificats CA, fuseau horaire et utilisateur non root.

FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27 AS build
ARG TARGETOS TARGETARCH TARGETVARIANT
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/bsms .

FROM gcr.io/distroless/static-debian13:nonroot
ARG VERSION=dev
LABEL org.opencontainers.image.title="bsms" \
      org.opencontainers.image.description="Passerelle SMS Linux via un téléphone appairé en Bluetooth (MAP) : envoi, lecture, lots, en CLI ou par API" \
      org.opencontainers.image.source="https://github.com/adriens/bsms" \
      org.opencontainers.image.licenses="AGPL-3.0-only" \
      org.opencontainers.image.version="${VERSION}"
COPY --from=build /out/bsms /usr/local/bin/bsms
ENTRYPOINT ["/usr/local/bin/bsms"]
CMD ["serve", "--json"]
