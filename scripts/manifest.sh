#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
manifest=localhost/unipush:release
if podman manifest exists "$manifest";then podman manifest rm "$manifest";fi
podman manifest create "$manifest"
for arch in amd64 arm64; do
  dest="bin/images/$arch"
  mkdir -p "$dest/data"
  chmod +x "$dest/bin/"*
  podman build --platform "linux/$arch" -f scripts/Containerfile --manifest "$manifest" "$dest"
done
podman manifest inspect "$manifest"
