# amphi-api — UniSys backend

Go modular monolith on Postgres for the University System: spec-first HTTP API, outbox-driven worker,
row-level-security multi-tenancy. Structure follows the zennotes **LLD Application Bootstrap**,
**LLD README**, **LLD Platform, Database and Tenancy** and **LLD Access, Outbox, Audit and Gates**
(ADR-002, ADR-003, ADR-004, ADR-008).

## Layout

```
cmd/
  api/        HTTP API (/v1), provider callbacks, student portal (later)
  worker/     outbox dispatcher, jobs, schedules
  migrate/    up | down | status | reset | verify   (owner role)
  devtool/    local only: seed tenants
api/          OpenAPI 3.1 per context (common, finance, lifecycle) + oapi-codegen configs
db/
  migrations/ goose SQL, embedded into every binary (db/embed.go)
  init/       local Postgres roles: unisys_owner, unisys_app, unisys_platform
internal/
  platform/   config, apperr, httpx, i18n (EN/FR), clock, ids, money, actor, telemetry
  database/   pools, Tx/ReadTx (sets app.tenant_id + app.actor_id), Conn(ctx), schema checks
  tenancy/    host → tenant resolver + middleware, supervision
  access/     actions, policy, Authorizer (fails closed until S-06)
  outbox/     Publish, Registry, Dispatcher
  audit/      append-only Record
  gate/       Provider, Registry, Enforce
  lifecycle/  student, registration
  finance/    fee, hold, payment
  server/     composition root: build, infra, modules, adapters, http, api, middleware, gates, worker, checks, app
    gen/      oapi-codegen output (committed)
web/student/  templ + htmx portal, Paper design tokens
tools/fakeagg fake MoMo/Orange aggregator
```

Every feature package has `<name>.go` (aggregate), `events.go`, `ports.go` (consumer-defined interfaces),
`service.go`, `store.go`, `queries.sql`, `db/` (sqlc output) and, where needed, `http.go`, `subscribers.go`
and `gates.go`. `.golangci.yml` enforces the import rules with depguard: no pgx/net/http in domain or
service files, no feature-to-feature imports, and plumbing never imports features.

## Run locally

```bash
cp .env.example .env
make dev            # compose up → migrate up + verify → seed → api + worker with air
```

Then `curl -H 'Host: uba.localhost' localhost:8080/v1/me/fees` returns `401` Problem Details until OIDC lands.

| Target | Does |
|---|---|
| `make gen` | sqlc + oapi-codegen + templ (CI checks `git diff --exit-code`) |
| `make lint` | golangci-lint v2.15 (built with your Go, needed for Go 1.27) |
| `make test` / `test-int` / `e2e` | unit / Postgres integration / flow tests |
| `make migrate-new name=…` | new goose migration from `db/migration_template.sql` (RLS footer) |
| `make images` | api, worker, migrate images (distroless, non-root) |

New tenant tables must end with `select enable_tenant_rls('<table>');`. `migrate verify` and the api's
start-up checks refuse to run if any table with `tenant_id` lacks a forced RLS policy.

## Status

The shared plumbing is in place and checked against real Postgres: config, Problem Details, i18n, tenancy,
`database.Tx`, RLS, the audit grants, start-up checks, graceful shutdown and the gate registry. Feature
packages are skeletons whose stores return "not implemented". Next is the **S-06 slice** (fees + holds read path).
`TODO(...)` markers name the LLD or ADR each gap belongs to.
