.PHONY: run-api build run test vet tidy docker db-up db-down db-status db-new

build: web-build
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/server ./cmd/server

run: web-build
	go run ./cmd/server

test:
	go test -race ./...

vet:
	go vet ./...

tidy:
	go mod tidy

docker:
	docker compose up --build

db-up:
	dbmate --migrations-dir ./db/migrations --schema-file ./db/schema.sql up

db-down:
	dbmate --migrations-dir ./db/migrations --schema-file ./db/schema.sql down

db-status:
	dbmate --migrations-dir ./db/migrations status

db-new:
	dbmate --migrations-dir ./db/migrations new $(name)

.PHONY: web-install web-dev web-build
web-install:
	cd web && pnpm install

# Hot-reload UI on :3800 (proxies browser sessions to the API on :8080)
web-dev:
	cd web && pnpm dev

web-build:
	cd web && pnpm install --frozen-lockfile && pnpm build && touch dist/.gitkeep

# API only, no UI rebuild (pair with web-dev)
run-api:
	go run ./cmd/server
