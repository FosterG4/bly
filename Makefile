.PHONY: build test vet check run-hub web-build web-check clean docker-up docker-down

VER ?= 1.0.0

build:
	go build -o bin/gbackup-hub ./hub
	go build -ldflags "-X main.agentVersion=$(VER)" -o bin/gbackup-agent ./agent

test:
	go test ./...

vet:
	go vet ./...

# Everything CI should run: Go vet/tests and the dashboard checks.
check: vet test web-check

run-hub:
	GBACKUP_HUB_ADDR=:8443 ./bin/gbackup-hub

web-build:
	cd web && pnpm install --frozen-lockfile && pnpm build

web-check:
	cd web && pnpm lint && pnpm typecheck && pnpm test

clean:
	rm -rf bin

# Local stack: Postgres + hub + dashboard in Docker (dashboard on http://localhost:3000).
docker-up:
	docker compose up -d --build

docker-down:
	docker compose down -v
