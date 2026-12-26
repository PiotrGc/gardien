#!/usr/bin/env bash
# Lance une commande Go dans l'image officielle épinglée : Go n'est pas installé sur l'hôte.
# Exemples : bash scripts/go.sh go vet ./...    bash scripts/go.sh go build -trimpath -o gardien .
#            bash scripts/go.sh env CGO_ENABLED=1 go test -race -count=1 ./...
# Seul ce dépôt est monté dans le conteneur : les tests ne peuvent pas toucher aux vrais fichiers sensibles du PC.
# Docker est rootless : root dans le conteneur = mon compte sur l'hôte (jamais de « -u $(id -u) »).
set -euo pipefail

# Go 1.27.5, épinglé par digest : la même image que sonde et racine.
IMAGE="golang@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb"

# --cap-drop ALL : sans CAP_DAC_OVERRIDE, même root se voit refuser un fichier en 000. Les tests des fichiers
# illisibles en ont besoin, sinon root lirait tout et ils ne prouveraient rien.
exec docker run --rm --cap-drop ALL --security-opt no-new-privileges \
	-v "$PWD":/src -w /src \
	-v gardien-gomod:/go/pkg/mod \
	-v gardien-gocache:/root/.cache/go-build \
	-e CGO_ENABLED=0 \
	"$IMAGE" "$@"
