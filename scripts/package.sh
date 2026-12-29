#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
: "${SIGNING_KEY:?set SIGNING_KEY to an Ed25519 private key file}"
mkdir -p dist bin
go build -o bin/pack ./cmd/pack
export CGO_ENABLED=0 GOOS=linux
for arch in amd64 arm64; do
  GOARCH=$arch go build -trimpath -ldflags='-s -w' -o "bin/adapter-$arch" ./cmd/adapter
done
for manifest in plugins/*.yaml; do
  if grep -q '^runtime: process' "$manifest"; then
    bin/pack "$SIGNING_KEY" "$manifest" amd64=bin/adapter-amd64 arm64=bin/adapter-arm64
  else
    bin/pack "$SIGNING_KEY" "$manifest"
  fi
done
cd dist && sha256sum ./*.upkg > SHA256SUMS
