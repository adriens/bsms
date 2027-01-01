# Image d'analyse pour Anthropic oss-scanner (https://github.com/anthropics/oss-scanner).
#
# Le scanner construit cette image avec le dépôt comme contexte, puis coupe le
# réseau : tout ce dont le build et les tests ont besoin est récupéré ici.
# bsms est un seul module Go, en Go pur (CGO_ENABLED=0, SQLite modernc) ; les
# tests n'ont besoin ni de BlueZ ni de téléphone (faux téléphone, faux bus).

FROM docker.io/library/golang:1.27-bookworm

ENV DEBIAN_FRONTEND=noninteractive \
    CGO_ENABLED=0 \
    GOTOOLCHAIN=local \
    GOFLAGS=-mod=readonly

RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates git \
    && rm -rf /var/lib/apt/lists/*

# contrat du scanner : le dépôt vit dans l'image, en /src
COPY . /src
WORKDIR /src

RUN go mod download && go mod verify

# Build avec les infos de debug et sans inlining, pour des traces fidèles au
# source, puis compilation de tous les tests sans les lancer.
RUN go build -gcflags='all=-N -l' -o /usr/local/bin/bsms . \
    && go test -vet=off -count=1 -run '^$' ./...

# Tests rapides pour vérifier l'image, sans faire échouer le build.
RUN go test -count=1 ./... || echo "WARNING: go test a signalé des échecs"
