#!/usr/bin/env bash
# Only restore to a new Compose project. Never overwrite an existing deployment.
set -euo pipefail
cd "$(dirname "$0")/.."
dir=${1:?backup directory required}
project=${2:?new project name required}
[[ $project =~ ^[a-z][a-z0-9-]*$ ]] || exit 1
(cd "$dir" && sha256sum -c SHA256SUMS)
key=$(sed -n 's/^MASTER_KEY=//p' .env)
test -n "$key" && printf '%s' "$key" | sha256sum -c "$dir/key.sha256" || { echo 'Missing or incorrect MASTER_KEY' >&2; exit 1; }
for suffix in appdata pgdata; do
  if podman volume exists "${project}_$suffix"; then echo 'Use a new project name' >&2; exit 1; fi
done
pc=(podman compose -p "$project")
"${pc[@]}" up -d postgres
db=$(podman ps -q --filter "label=com.docker.compose.project=$project" --filter label=com.docker.compose.service=postgres)
for i in {1..60};do
  if podman exec "$db" pg_isready -h 127.0.0.1 -U unipush -d unipush >/dev/null;then break;fi
  sleep 1
done
podman exec -i "$db" pg_restore --exit-on-error --single-transaction -U unipush -d unipush < "$dir/database.dump"
podman volume exists "${project}_appdata" || podman volume create "${project}_appdata"
podman volume import "${project}_appdata" "$dir/appdata.tar"
echo "Restore complete. Verify the backup before starting project $project. Pending deliveries can resume on startup."
