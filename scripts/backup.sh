#!/usr/bin/env bash
# Consistent snapshot. The decryption key is kept outside this archive.
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
project=${COMPOSE_PROJECT_NAME:-$(basename "$PWD")}
dir="${1:-backups/$(date -u +%Y%m%dT%H%M%SZ)}"
mkdir -p "$(dirname "$dir")"
mkdir "$dir"
app=$(podman ps -q --filter "label=com.docker.compose.project=$project" --filter label=com.docker.compose.service=unipush)
db=$(podman ps -q --filter "label=com.docker.compose.project=$project" --filter label=com.docker.compose.service=postgres)
test -n "$app" && test -n "$db" || { echo 'Start the stack first' >&2; exit 1; }
volume=$(podman inspect --format '{{range .Mounts}}{{if eq .Destination "/app/data"}}{{.Name}}{{end}}{{end}}' "$app")
test -n "$volume"
podman exec "$app" sh -c 'printf %s "$MASTER_KEY" | sha256sum' > "$dir/key.sha256"
podman stop -t 30 "$app" >/dev/null
trap 'podman start "$app" >/dev/null' EXIT
podman exec "$db" pg_dump -U unipush -Fc unipush > "$dir/database.dump"
podman volume export "$volume" > "$dir/appdata.tar"
(cd "$dir" && sha256sum database.dump appdata.tar key.sha256 > SHA256SUMS)
echo "$dir"
