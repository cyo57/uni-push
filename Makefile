.PHONY: build test up down
build:
	cd web && pnpm install --frozen-lockfile && pnpm build
	go build -o bin/adapter ./cmd/adapter
	go build -o bin/server .

test: build
	go vet ./...
	go test ./...

up:
	./scripts/init.sh
	@if env | grep -Eiq '^(https?|all)_proxy=https?://(localhost|127\.0\.0\.1):'; then \
		podman compose --podman-build-args='--network=host' build; \
	else podman compose build; fi
	podman compose up -d --no-build
	@cid=$$(podman ps -q --filter label=com.docker.compose.project=$${COMPOSE_PROJECT_NAME:-$$(basename "$$PWD")} --filter label=com.docker.compose.service=unipush); \
	if [ -n "$$cid" ] && [ "$$(podman inspect --format '{{.Image}}' "$$cid")" != "$$(podman image inspect --format '{{.Id}}' "$$(podman inspect --format '{{.ImageName}}' "$$cid")")" ]; then \
		podman compose up -d --no-build --no-deps --force-recreate unipush; \
	fi

down:
	podman compose down
