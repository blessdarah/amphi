# Student web portal

Server-rendered by the `api` binary with **templ + htmx** (ADR-003 §9). It calls the same
application services as `/v1`, so no business rule lives here.

- `*.templ` → `*_templ.go` via `make gen-web` (generated code is committed).
- `static/tokens.css` holds the design tokens exported from the Paper design system.
- Pages must stay under the 3G budget (NFR-PERF-02) and work without JavaScript where possible.
