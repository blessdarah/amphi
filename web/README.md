# Web app

Server-rendered by the `api` binary with **templ + htmx** (ADR-003 §9). It calls the same
application services as `/v1`, so no business rule lives here. Each school's app is on its own
host, like its API: `http://uba.localhost:8080/` locally.

## Layout

`web/` is the base every area shares. `web/components` is the component library. Each area, such as `web/student` or `web/admin`, is a package of its own pages.

| Path | What |
|---|---|
| `routes.go` | `Routes(Deps, areas...)`: static assets, sign-in problems, each area's pages, then a 404. `internal/server/http.go` mounts it at `/` behind tenancy, the language middleware and the web session |
| `render.go` | `Render`: a full page, or only the content for an htmx request that swaps part of a page. `View` / `NewView`: language, school, signed-in state, CSRF token, catalogue text (`v.T("web.…")`). `RequireUser` sends anyone signed out to sign-in |
| `layout.templ` | The document (head, styles, htmx), `Frame` (the top bar: school, sign in or out) and `CSRFField` |
| `errors.templ` | The 404 page and the sign-in problem page |
| `components/` | The pieces of the Paper design system, one file per board (below) |
| `static/` | Embedded in the binary and served at `/static/…?v=<hash of the assets>`, cached for a year |
| `static/tokens.css` | Design tokens exported from Paper ("University System" → Design system). Don't edit by hand |
| `static/components.css` | The components' styles, one section per Paper board |
| `static/app.css` | Page layouts: the top bar, the set-up wizard |
| `static/htmx.min.js` | htmx 2.0.4, vendored (no CDN). Its indicator styles are in `app.css`: the CSP blocks the inline ones it would add |
| `student/` | The student area: `Pages(Deps)` returns a `web.Area`. `/` is the student Home (S02): the student frame (top bar, a tab bar on a phone) in `home.templ`, its data in `home.go`. Staff who open `/` go on to `/home`. `POST /me/language` saves the language chosen with EN \| FR. The Fees tab (S-06 to S-09, Paper S04): `/fees` fees and holds (`fees.go`); `/fees/pay` and `/fees/payments/{id}` paying by MoMo or Orange Money, one Idempotency-Key per form, the pending page polling `…/status` with htmx (`pay.go`); `/fees/slips…` bank slips, the photo posted as a file and put at the service's presigned URL by the server, so no JavaScript is needed (`slips.go`); `/fees/payments` history, `/fees/receipts/{id}` and its `/pdf` (`receipts.go`). Courses → Registration (S-10, S-11) at `/courses/registration…` (`registration.go`, `registration.templ`): the gates (window dates, enrolment, a hold with Pay instalment → `/fees`), the draft with locked required courses, the credit counter and the electives to add, switch or remove (htmx swaps `#x-reg` in place; plain forms without JavaScript); `/review` → `/submit` → `/done` with the reference (an Idempotency-Key per review page); once registered, add/drop at `/change` (one change set as a query) → `/change/review` (the diff) → confirm, and the change history; `/requests`: late registration and more credits. The Requests tab (S-01 to S-05, `records.go`, `records.templ`): `/requests` (first-days checklist, status requests, corrections), `/profile` (contacts; locked fields link to a correction), `/documents`, `/requests/correction`, `/requests/status?kind=`. Files are sent with the form and put in the files module's upload slot by the server, so uploads need no JavaScript. The inbox (S-26, `inbox.go`, `inbox.templ`): the bell with its badge in the frame, `/inbox` (filters, opening an item marks it read and goes to the screen it names: `linkHref` in `frame.go`), `/inbox/preferences`, `/inbox/announcements/{id}` |
| `dash/` | What both Homes share: where today falls in the calendar (`CurrentTerm`, `Windows` with a Dean's overrides, `Upcoming` deadlines), and dates and numbers in the page's language |
| `admin/` | The staff area: the set-up wizard (A-01, P0-01) at `/setup`; Setup → People & access (A-02, P0-02): roles, duty rules, history, preview at `/admin/roles…`, scopes and assigning at `/admin/scopes`; Academics → Faculties & departments (A-03, P0-03) at `/admin/structure…`: the faculties list, every department, the org chart, a faculty's page, the drawers that create, edit, move, archive and appoint, and the spreadsheet import; the staff Home (A-22, P6-22) at `/home`, built around the person's main role (`home.go`, `home.templ`); the school's logo at `/institution/logo`. `shell.go` builds the rail and each module's context panel (Setup, Academics). `routes.go` is only the route table. Each flow's handlers sit beside its templates: `setup.go` and `institution.go` (logo, campuses) with `wizard.templ`, whose page state is in `wizard.go`; `access.go` with `access.templ`; `structure.go` and `structure_import.go` with `structure.templ` and `structure_import.templ`. `helpers.go` holds what more than one flow uses |
| `admin/` · Money | Money → Fee structures (A-09, P2-09) at `/admin/fees/structures…`: a year's coverage matrix (programme × level × category) and every version, starting a draft from a cell or the New drawer, copying another year, a structure's items and instalments (edited while a draft), the sample invoice and publishing checks, publish, new version, delete a draft (`fees.go`, `fees.templ`). Money → Reconciliation (A-10, P2-10) at `/admin/reconciliation…`: today's total and queue ages, slips to check (the cashier confirms against the statement or rejects, with the slip photo), slips to approve (the Bursar, one or a batch, never their own confirmation), statement import (pasted lines), unmatched lines to assign by matricule or close, and what's done (`reconciliation.go`, `reconciliation.templ`). `money.go` holds the Money panel, amounts in XAF and the Home's money widgets (collected today, slips and lines waiting) |
| `admin/` (students, semester, communications) | Students (P3-13, P3-14): matriculation (A-13) at `/admin/matriculation…`: the ready list with its CSV/XLSX import, the matricule preview, the batch with each person's outcome, and importing existing students (a dry run first); records (A-14) at `/admin/students…`: the table in the caller's scope, a student's record with the status-change drawer, the documents review queue, record corrections and status changes (officer enters, Vice-Dean decides, Registrar records). Students → Registration (A-17, P4-17) at `/admin/registration…`: the progress board by programme and level, who hasn't registered and what blocks them, the exceptions queue. Academics → Course offerings (A-15, P4-15) at `/admin/offerings…`: a department's offerings for a semester, start from curriculum, the group drawer (lecturers, weekly slots, capacity), submit, the Dean's approve or return, withdraw, the class list. Communications → Announcements (M28) at `/admin/announcements…`: compose to an audience in the sender's scope, sent with reach and reads, retract. Handlers and templates: `matriculation.go`, `students.go`, `window.go`, `offerings.go`, `announcements.go`, each with its `.templ`; `semester.go` has the Students and Communications panels and the semester picker. Each page asks its service what the caller may do (`CanManageOfferings`, `RightsOn`, `CanSendTo` …) and shows only those actions |

An area imports `unisys/web` and `unisys/web/components`. `web` never imports an area; the server passes the areas in:
`web.Routes(web.Deps{…}, webAuth.Register, student.Pages(…), admin.Pages(…))`.

## Components

Each component takes a props struct and matches a board on the Paper "Design system" page. Pages compose them; they don't restyle them.

| File | Paper board | Components |
|---|---|---|
| `button.templ` | 03 Buttons · Rich | `Button`, `LinkButton`. Variants `Primary`, `Secondary`, `Destructive`, `Ink`, `Ghost`; sizes `Small` (32), default (40), `Large` (48) |
| `field.templ` | 04 Inputs · Soft well | `Field` (label, optional tag, hint or error around a control), `TextInput` (with `Prefix`, `Mono`), `Select`, `Segmented`, `Toggle` |
| `alert.templ` | 05 Alerts | `Alert` (tinted well, lit badge, optional action), `Banner` (one line), `Inline` (under a field), `Note` (quiet grey) |
| `card.templ` | 06 Components | `Card`, `ToggleCard` (a module card), `Summary` (the review list) |
| `stepper.templ` | P0-01 step panel | `Stepper` with steps to do, current, done or with an error |
| `shell.templ` | 08 Shell and breadcrumb | `Shell` (module rail + context panel + page; no panel when it has no title or groups, as on Home), `PageHeader` (breadcrumb, title, actions) |
| `table.templ` | 07 Tabs · 09 Tables · 14 Count pill | `UnderlineTabs` (a tab without `Href` shows greyed out: not built yet), `FilterTabs`, `CountPill`, `TableCard` (style `<table class="c-table">` inside; `Filters` and `Pager` slots), `FilterBar` (applied filters as chips, "+ Filter" menu, "N match"), `Pager` (rows per page, "1–25 of 412", previous/next), `Search`, `Avatar`, `Tag`, `Status`, `Mark` (a permission cell) |
| `overlay.templ` | 11 Overlays · 12 States | `Drawer`, `Dialog` (open when the page's URL asks, closed by links, so no JavaScript is needed), `EmptyState` |
| `dashboard.templ` | 07 Tabs and cards · dashboard kit | `Glance` (the "at a glance" band of `Figure`s, folds away without JavaScript), `ListCard`, `TaskRow`, `DuePill`, `DateRow` (a deadline on a calendar page), `ListEmpty` |
| `icon.templ` | Line icons | `Icon(name, size)`, drawn in `currentColor` |

A new component: draw or find it in Paper first, add a `.templ` named after its board, put its styles in that board's section of `components.css` (`c-<name>`, `c-<name>__part`, `c-<name>--variant`), and add a render test to `components_test.go`.

## Sign-in

`internal/identity/web.go`: the authorization-code flow with PKCE against the school's realm (client `unisys-web`), then a server-side session (`web_sessions`) behind an HttpOnly cookie. A page runs as the signed-in user, like `/v1`.
- **Routes:** `/auth/login?next=`, `/auth/callback`, `POST /auth/logout`, which also ends the Keycloak session.
- **CSRF:** every unsafe request needs the session's CSRF token. Forms post it as `_csrf` (`web.CSRFField`). htmx sends it as `X-CSRF-Token`, from `hx-headers` on `<body>`.
- **Locally**, `unisys-web` is a public client on any `http://<school>.localhost:*` address. In staging and production, set `OIDC_WEB_CLIENT_SECRET` for a confidential client. Cookies are then `Secure` with the `__Host-` prefix.

## Working on it

- `*.templ` → `*_templ.go` via `make gen-web`. The generated code is committed. `make dev` reloads on `.templ`, `.css` and `.js` changes, but run `make gen-web` first for templates.
- **Text** comes from the i18n catalogues (`web.*` keys in `internal/platform/i18n/catalogue/{en,fr}.json`, `web.<area>.*` for an area's pages), so every page works in English and French. The language follows the user's preference, then `Accept-Language`, then the school's default.
- **`hx-boost` is on** for the whole body: links and forms swap the page without a full reload, and still work without JavaScript. Error answers swap in too (a form with mistakes comes back 422).
- **Weight and CSP:** pages must stay under the 3G budget (NFR-PERF-02) and work without JavaScript where possible. The strict Content-Security-Policy allows no inline scripts or styles: put them in `static/`.
- **List tables** follow Paper "09 Tables": filter tabs (with counts) and search in the toolbar, the applied filters as chips with "+ Filter" and "N match" under it, and the pager in the footer. The table's state lives in the query string (filters, `q`, `page`, `rows`), so it is a link and works without JavaScript. `web.TableOf(r.URL)` reads it; `Href` changes one key and goes back to page 1, `Keep` is the search form's hidden fields, `Slice` cuts a loaded list to the page, `Filters` and `Pager` build the props. Lists too big to load whole page in SQL (`Offset`, `Size`) and count with the same filter. Fixed tables that aren't lists (a permission matrix, a fee grid, a registration's own courses, an import preview) have no pager.
- **Tests:** `go test ./web/...` renders pages without a server. `TestSetupWizard` (integration) walks the wizard through the real router.

## Not built yet

- On the Homes, widgets whose module isn't built show "comes with …" or an empty state: the Inbox (A-22), recent activity (the audit log), results (M15), fee collection (M18), teaching (M10), timetable (M09), announcements (M28). Of the Setup panel, only Roles & permissions, Scopes and Data import are pages yet; of the Academics panel, only Faculties & depts and Course offerings; of the Students panel, Overview, Admissions and Holds aren't pages yet. The others show greyed out, as do a faculty's tabs other than Departments.
- The student pages beyond Home, Courses, Fees and Requests: results. On the Pay sheet, the phone number isn't prefilled from the profile yet (`me` has no verified phone). On registration, clashes and seats are checked when a course is added (no check before the click), prerequisites and carry-overs wait for M15. In the Requests tab, a returned status request can be taken back but not resubmitted yet; phone OTP (S-01/S-02) waits for the API.
- Students and semester: adding or editing one person on the ready list (the import does it), resending an activation email, resubmitting or cancelling a returned status request, and reminders from the registration board.
- The Geist font isn't vendored yet, so pages use the system font.
- Money: of its panel, only Fee structures and Reconciliation are pages yet (Overview, Payment channels, Scholarships, Invoices and Payments show greyed). No staff list of mobile money payments, no providers set-up, no statement file upload (lines are pasted), no late penalty or VC approval of fees. On the Home, only cashiers and the Bursar see today's collections; others still see "comes with M18".
