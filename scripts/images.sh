#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
test -f web/dist/index.html
for arch in amd64 arm64; do
  dest="bin/images/$arch"
  mkdir -p "$dest/bin" "$dest/plugins"
  cp plugins/*.yaml "$dest/plugins/"
  export CGO_ENABLED=0 GOOS=linux GOARCH=$arch
  go build -trimpath -ldflags="-s -w" -o "$dest/bin/server" .
  go build -trimpath -ldflags="-s -w" -o "$dest/bin/adapter" ./cmd/adapter
done
