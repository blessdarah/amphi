# Web app

Server-rendered by the `api` binary with **templ + htmx** (ADR-003 §9). It calls the same
application services as `/v1`, so no business rule lives here. Each school's app is on its own
host, like its API: `http://uba.localhost:8080/` locally.

## Layout

`web/` is the base every area shares. Each area, such as `web/student`, is a package of its own pages.

| Path | What |
|---|---|
| `routes.go` | `Routes(Deps, areas...)`: static assets, each area's pages, then a 404 for anything else. `internal/server/http.go` mounts it at `/` behind tenancy and the language middleware |
| `render.go` | `Render`: a full page, or only the content for an htmx request that swaps part of a page. `View` / `NewView`: language, school and catalogue text (`v.T("web.…")`) |
| `layout.templ` | The page shell: tokens, styles, htmx, top bar, `<main id="main">` |
| `errors.templ` | The 404 page |
| `static/` | Embedded in the binary and served at `/static/…?v=<build>`, cached for a year |
| `static/tokens.css` | Design tokens exported from the Paper design system. Don't edit by hand |
| `static/app.css` | Styles on top of the tokens |
| `static/htmx.min.js` | htmx 2.0.4, vendored (no CDN). Its indicator styles are in `app.css`: the CSP blocks the inline ones it would add |
| `student/` | The student area. `Pages(Deps)` returns a `web.Area` that adds its routes. One `.templ` per page or group of fragments |

An area imports `unisys/web`; `web` never imports an area, and the server passes the areas in:
`web.Routes(web.Deps{…}, student.Pages(student.Deps{…}))`.

## Working on it

- `*.templ` → `*_templ.go` via `make gen-web`. The generated code is committed. `make dev` reloads on `.templ`, `.css` and `.js` changes, but run `make gen-web` first for templates.
- Text comes from the i18n catalogues (`web.*` keys in `internal/platform/i18n/catalogue/{en,fr}.json`, `web.<area>.*` for an area's own pages), so every page works in English and French. The language follows `Accept-Language`, then the school's default.
- `hx-boost` is on for the whole body: links and forms swap the page without a full reload, and still work without JavaScript.
- Pages must stay under the 3G budget (NFR-PERF-02) and work without JavaScript where possible. The strict Content-Security-Policy allows no inline scripts or styles: put them in `static/`.
- Tests: `go test ./web/...` renders pages without a server.

## Not built yet

- Sign-in: OIDC authorization-code flow against the school's Keycloak realm, with a session cookie, giving pages an actor like `/v1` has.
- CSRF protection for forms, which comes with sign-in.
- The first real pages: S-06 fees and holds, then registration.
