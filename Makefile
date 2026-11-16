# UniSys API — LLD Application Bootstrap §9–§10.
SHELL := /bin/bash
-include .env
export

GOLANGCI      := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
OAPI_CODEGEN  := go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.8.2
TEMPL         := go run github.com/a-h/templ/cmd/templ@v0.3.1118
AIR           := go run github.com/air-verse/air@v1.67.4
GOOSE         := go run github.com/pressly/goose/v3/cmd/goose@v3.30.1
SQLC          := docker run --rm -v $(CURDIR):/src -w /src sqlc/sqlc:1.30.0

CONTEXTS := finance lifecycle
GEN_SPECS := common $(CONTEXTS)

.PHONY: help dev up down migrate-up migrate-down migrate-status migrate-verify migrate-new seed \
        run-api run-worker gen gen-sql gen-api gen-ts gen-web i18n-check lint test test-int e2e build images clean

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-16s\033[0m %s\n",$$1,$$2}'

# ---------- local development ----------
dev: up migrate-up seed ## compose up → migrate → seed → api + worker with live reload
	@trap 'kill 0' EXIT; $(AIR) -c .air.api.toml & $(AIR) -c .air.worker.toml & wait

up: ## Start the compose stack (postgres, minio, idp, mailpit, fake-aggregator)
	docker compose up -d --wait postgres minio mailpit fake-aggregator idp

down: ## Stop the compose stack
	docker compose down

run-api: ## Run the api once (no live reload)
	go run ./cmd/api

run-worker: ## Run the worker once (no live reload)
	go run ./cmd/worker

seed: ## Seed two tenants (uba.localhost, inst.localhost)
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
gen: gen-sql gen-api gen-web ## All code generation (generated code is committed)

gen-sql: ## sqlc: queries.sql → internal/**/db
	@if grep -q '^  - engine' sqlc.yaml; then $(SQLC) generate; else echo 'sqlc: no packages configured yet (see sqlc.yaml)'; fi

gen-api: ## oapi-codegen: api/<context>.yaml → internal/server/gen/<context>api
	@for c in $(GEN_SPECS); do mkdir -p internal/server/gen/$${c}api; $(OAPI_CODEGEN) -config api/oapi-$$c.yaml api/$$c.yaml; done

gen-ts: ## openapi-typescript: api/*.yaml → clients/ts
	@for c in $(CONTEXTS); do npx --yes openapi-typescript@7 api/$$c.yaml -o clients/ts/$$c.ts; done

gen-web: ## templ: web/student/**/*.templ → *_templ.go
	$(TEMPL) generate -path web/student

i18n-check: ## Every error code and gate reason exists in EN and FR
	go test ./internal/platform/i18n/ -run TestCataloguesHaveSameKeys

# ---------- quality ----------
lint: ## golangci-lint (depguard import rules, vet, staticcheck)
	$(GOLANGCI) run ./...

test: ## Unit tests
	go test -race ./...

test-int: ## Integration tests against real Postgres (testcontainers), incl. the RLS harness
	go test -race -tags integration ./...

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
