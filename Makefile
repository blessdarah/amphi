# UniSys API — LLD Application Bootstrap §9–§10.
SHELL := /bin/bash
-include .env
export

GOLANGCI      := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
TEMPL         := go run github.com/a-h/templ/cmd/templ@v0.3.1118
AIR           := go run github.com/air-verse/air@v1.67.4
GOOSE         := go run github.com/pressly/goose/v3/cmd/goose@v3.30.1
SQLC          := go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1  # needs cgo (pg_query)


.PHONY: help dev up down migrate-up migrate-down migrate-status migrate-verify migrate-new seed \
        run-api run-worker gen gen-sql gen-api gen-ts gen-web i18n-check lint test test-int e2e build images clean

# The api's internal metrics listener in local runs, for Prometheus (docker-compose.yml).
METRICS_ADDR ?= 127.0.0.1:9091

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-16s\033[0m %s\n",$$1,$$2}'

# ---------- local development ----------
dev: up migrate-up seed ## compose up → migrate → seed → api + worker with live reload
	@trap 'kill 0' EXIT; $(AIR) -c .air.api.toml & $(AIR) -c .air.worker.toml & wait

up: ## Start the compose stack (postgres, s3, idp, mailpit, fake-aggregator, prometheus, alertmanager)
	docker compose up -d --wait postgres s3 mailpit fake-aggregator idp alertmanager prometheus

down: ## Stop the compose stack
	docker compose down

run-api: ## Run the api once (no live reload)
	go run ./cmd/api

run-worker: ## Run the worker once (no live reload)
	go run ./cmd/worker

seed: ## Seed two tenants with students, fees and holds (idempotent)
	go run ./cmd/devtool seed

# ---------- migrations ----------
migrate-up: ## Apply migrations as the owner role, then verify
	go run ./cmd/migrate up
	go run ./cmd/migrate verify

migrate-down: ## Roll back the last migration
	go run ./cmd/migrate down

migrate-status: ## Show migration status
	go run ./cmd/migrate status

migrate-verify: ## Assert RLS forced, app role grants, audit_log append-only
	go run ./cmd/migrate verify

migrate-new: ## New numbered migration with the RLS footer: make migrate-new name=create_invoices
	@test -n "$(name)" || (echo "usage: make migrate-new name=..." && exit 1)
	$(GOOSE) -dir db/migrations -s create $(name) sql
	@f=$$(ls -t db/migrations/*_$(name).sql | head -1); cp db/migration_template.sql $$f; echo "created $$f"

# ---------- code generation ----------
gen: gen-sql gen-api gen-web gen-index ## All code generation (generated code is committed)

gen-sql: ## sqlc: queries.sql → internal/**/db
	@if grep -q '^  - engine' sqlc.yaml; then $(SQLC) generate; else echo 'sqlc: no packages configured yet (see sqlc.yaml)'; fi

gen-api: ## OpenAPI: huma operations in internal/server/*http → api/openapi.yaml
	go run ./cmd/api openapi > api/openapi.yaml

gen-ts: gen-api ## openapi-typescript: api/openapi.yaml → clients/ts/api.ts
	npx --yes openapi-typescript@7 api/openapi.yaml -o clients/ts/api.ts

gen-index: gen-api ## Service index comments: who calls each service method (API, web, other modules)
	go run ./cmd/svcindex

gen-web: ## templ: web/**/*.templ → *_templ.go
	$(TEMPL) generate -path web

i18n-check: ## Every error code and gate reason exists in EN and FR
	go test ./internal/platform/i18n/ -run TestCataloguesHaveSameKeys

# ---------- quality ----------
lint: ## golangci-lint (depguard import rules, vet, staticcheck)
	$(GOLANGCI) run ./...

test: ## Unit tests
	go test -race ./...

test-int: ## Integration tests against the migrated + seeded database (RLS harness, S-06)
	go test -race -count=1 -tags integration ./...

e2e: ## Flow tests (S-06, S-07…) against api + worker + fake aggregator
	go test -tags e2e ./e2e/...

# ---------- build ----------
VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo dev)
build: ## Build static binaries into ./bin
	@for b in api worker migrate devtool; do CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/$$b ./cmd/$$b; done

images: ## Build api, worker and migrate images
	@for b in api worker migrate; do docker build --build-arg BIN=$$b --build-arg PKG=./cmd/$$b --build-arg APP_VERSION=$(VERSION) -t unisys-$$b:$(VERSION) .; done

clean:
	rm -rf bin tmp
