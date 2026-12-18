.PHONY: dev migrate test integration integration-byo integration-router lint build web mocks tidy server ingest core acceptance vendorconnect

COMPOSE = docker compose -f deployments/docker-compose.yml

export DATABASE_URL ?= postgres://ingestra:ingestra@localhost:5432/ingestra?sslmode=disable
export PIPELINE_DATABASE_URL ?= postgres://pipeline:pipeline@localhost:5434/ingestra_pipeline?sslmode=disable
export KAFKA_BROKERS ?= localhost:29092
export ENCRYPTION_KEY ?= MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=
export SESSION_SECRET ?= local-dev-session-secret-change-me
export BOOTSTRAP_ADMIN_USER ?= admin
export BOOTSTRAP_ADMIN_PASSWORD ?= changeme-local-only
export DEV_MODE ?= true
export COOKIE_SECURE ?= false
export PUBLIC_BASE_URL ?= http://localhost:8080
export PUBLIC_WEBHOOK_BASE_URL ?= http://localhost:8081

tidy:
	go mod tidy

build: web
	go build -o bin/ ./cmd/server ./cmd/ingest ./cmd/core ./cmd/acceptance ./cmd/vendorconnect ./cmd/migrate

server core acceptance vendorconnect:
	go run ./cmd/$@

ingest:
	HTTP_ADDR=:8081 go run ./cmd/ingest

web:
	cd web && npm ci && npm run build

migrate:
	go run ./cmd/migrate up

test:
	go test ./...

lint:
	go vet ./...
	cd web && npm run build --if-present

dev:
	$(COMPOSE) up -d --wait postgres pipeline-postgres kafka
	$(MAKE) migrate
	@echo "In separate terminals run: make server, make ingest, make core, make acceptance, make vendorconnect"

integration:
	INGESTRA_LIVE=1 go test ./tests/integration/ -count=1 -timeout 240s -v

integration-byo:
	INGESTRA_LIVE=1 INGESTRA_BYO_LIVE=1 go test ./tests/integration/ -run '^TestBYO_' -count=1 -timeout 240s -v

integration-router: export TENANCY_TEST_PG ?= postgres://tenant:tenant@127.0.0.1:5433/tenant?sslmode=disable
integration-router: export TENANCY_TEST_KAFKA ?= 127.0.0.1:39092
integration-router:
	go test ./internal/tenancy -run '^TestRouterIntegration$$' -count=1 -timeout 240s -v

mocks:
	go run ./tests/mocks
