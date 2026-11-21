# Manual test: the set-up wizard in the web app (A-01, Paper P0-01)

The first administrator of a new school signs in to the web app and gives it a name, an identity, campuses, conventions and modules, in six steps. It runs on the seeded onboarding school **New University** (`newu`). The automated versions are `TestWebSignInGuards` and `TestSetupWizard` in `internal/server/itest/web/setup_test.go`, and `TestSysadminSetsProfileWhileOnboarding` in `internal/server/itest/foundation/institution_profile_test.go`.

## Before you start

The web app signs in through each school's Keycloak realm with its own client, `unisys-web`. After pulling this change, regenerate the realms and recreate Keycloak once. This resets Keycloak to the seeded logins.

```bash
APP_ENV=local go run ./cmd/devtool keycloak
```

```bash
docker compose up -d --force-recreate idp
```

```bash
make migrate-up
```

Then restart `make dev`, so live reload also watches `.css` and `.js`.

## Sign in and out

| Address | What happens |
|---|---|
| `http://newu.localhost:8080/setup` | Not signed in: Keycloak's sign-in page for New University, then back to `/setup` |
| Sign in as `sysadmin` / `password` | The wizard opens at the step you reached |
| Sign in as `registrar` | "Only the system administrator can run set-up" (403) |
| **Sign out** in the top bar of `/` | Ends the session here **and** at Keycloak: the next sign-in asks for the password again |

Behind it:
- **The session** is server-side (`web_sessions`) behind an HttpOnly, SameSite=Lax cookie. Only a hash of the cookie is stored.
- **Ending:** a session ends after 2 hours unused, and after 12 hours in any case.
- **Account status** is checked on every request, as on the API: a suspended account is signed out.
- **Forms** carry a CSRF token: the `_csrf` field, or the `X-CSRF-Token` header that htmx adds. A post without it gets 403.

## The six steps

| Step | What to try | Expect |
|---|---|---|
| 1 · Welcome | Short code `N` | "2 to 10 letters or digits", the field turns red |
| | `NU`, English, **Start setup** | Step 2. Welcome turns green with "New University · NU" |
| 2 · Identity | **Upload** a PNG or JPEG logo | It shows in the card and in the step panel. An SVG or a file over 1 MB is refused |
| | Email `registrar` | "Enter an email address" |
| | Leave the email empty, pick a region, phone `6 77 12 34 56` | Saved as `+237 6 77 12 34 56`. Step 3 |
| 3 · Campuses | **Continue** with none | "Add at least one campus" |
| | Add "Main campus", Bambili, then "Bamenda town campus", Bamenda | The first is **Main**. Codes MAIN and BAMENDA are made from the names |
| | **Make main** on Bamenda | It moves to the top with the Main tag. The main campus can't be archived (`campus.is_main`) |
| 4 · IDs and conventions | Change the format to `NU{YY}-{FAC}-{XYZ}` | The preview turns into an error as you type |
| | `NU{YY}-{FAC}-{SEQ:4}`, year 2026/2027 | Preview `NU26-CS-0412`. Step 5 |
| 5 · Modules | Switch on Money only | "Money needs Students. Switch it on too, or switch Money off." |
| | Students, Money, Staff, Reports on, Halls off | Step 6 |
| 6 · Review | | "One thing to fix before you finish": the contact email. Identity is red in the panel, **Finish setup** is off |
| | **Fix it**, add `registrar@newu.cm`, then go to Review in the panel | Nothing to fix. **Finish setup** → "New University is set up" |

Also try:
- **Save and exit:** it saves the step and leaves. `/setup` then opens **Pick up where you left off**, with the steps done, who saved last and when.
- **One editor at a time:** sign in as a second system administrator while the first has the wizard open. They see who is editing, and can't take over for 15 minutes unless the first one saves and exits.
- **Language:** with `Accept-Language: fr`, or a French preference on the account, every page is in French.
- **Without JavaScript:** every step still works with plain form posts. Only the live matricule preview needs JavaScript.

## What it saves

| Step | Where | Notes |
|---|---|---|
| Welcome, Identity, IDs | `PATCH /v1/institution` rules | New fields: `motto`, `country` (2 letters) and `region`. While the school is onboarding, the system administrator may set profile fields, not only the registrar |
| Logo | `institution_logos` | PNG, JPEG or WebP up to 1 MB, served to anyone at `/institution/logo` |
| Campuses | `/v1/campuses` rules | New field `isMain`, and `POST /v1/campuses/{id}/make-main` |
| Modules | One group = several modules | Academics M06 M07 M09 M10 M11 M13 M14 M15 (always on) · Students M05 M08 M16 M22 M23 · Money M17 M18 M19 · Halls M20 · Staff M12 M24 · Reports M29. Library, research, facilities, helpdesk and communications are switched one by one |
| Progress | `setup_progress` | The step reached, the academic year, the editor's lock, finished or not |

Finishing the wizard isn't going live. Going live still needs faculties, departments and a published calendar (`school-setup.md`).

## Reset New University

```bash
docker compose exec -T postgres psql -U postgres -d unisys -c "begin; select set_config('app.tenant_id', (select id::text from tenants where slug='newu'), true); delete from unit_campuses where tenant_id = current_setting('app.tenant_id')::uuid; delete from campuses where tenant_id = current_setting('app.tenant_id')::uuid; delete from setup_progress where tenant_id = current_setting('app.tenant_id')::uuid; delete from institution_logos where tenant_id = current_setting('app.tenant_id')::uuid; delete from institution_profiles where tenant_id = current_setting('app.tenant_id')::uuid; update tenants set enabled_modules = '{}' where slug = 'newu'; commit;"
```
