# Manual test: who am I (GET and PATCH /v1/me)

What a front end calls once after sign-in to build its menu and active-role switcher. The automated versions are `TestMe` and `TestMeSetLocale` in `internal/server/itest/foundation/me_test.go`.

## Sign-in and sign-out

The API has no login or logout endpoint, by design.
- **Sign-in** happens at the institution's Keycloak realm. Apps use the authorization-code flow with PKCE. The guides use the password grant (below) only as a shortcut.
- **Every request** carries `Authorization: Bearer <access token>`. The API checks the signature, the realm and the expiry, then looks up the account.
- **Refreshing:** the app swaps its refresh token at Keycloak for a new access token.
- **Sign-out:** the app calls the realm's `…/protocol/openid-connect/logout` and drops its tokens.
- **Account status** is checked in our own database on every request. A suspended or deactivated account gets 403 `identity.account_disabled` straight away, even with an unexpired token. An invited account turns active at its first sign-in.

## What GET /v1/me returns

| Field | What |
|---|---|
| `userId`, `personId`, `givenNames`, `familyName`, `displayName` | The account and person |
| `locale` | The user's preferred language, else the institution's default: the language to start the app in |
| `institution` | `slug`, `status` (e.g. `onboarding`), `defaultLocale`, `timeZone` |
| `roles` | Roles held today: `role`, `roleName`, `scope`, the `unit` they're over (absent for institution-wide roles), `validFrom`/`validTo`, `acting`. A student has the `student` role with scope `self` |
| `staff` | Staff number, contract and email, for staff members |
| `student` | Id, matricule, status, level, programme and faculty, for students |
| `modules` | Modules switched on, core included: show only these in the menu |

Names (`roleName`, `unit.name`) follow `Accept-Language`, as on every endpoint. Anyone signed in can call it, and it only ever shows the caller's own data.

## Try it

```bash
tok() { curl -s -d grant_type=password -d client_id=unisys-dev -d username=$1 -d password=password http://localhost:8081/realms/${2:-uba}/protocol/openid-connect/token | jq -r .access_token; }
```

```bash
me() { curl -s -H "Host: ${2:-uba}.localhost" -H "Authorization: Bearer $(tok $1 ${2:-uba})" ${3:+-H "Accept-Language: $3"} localhost:8080/v1/me; }
```

```bash
me hod_csc | jq '{displayName, roles: [.roles[] | {roleName, scope, unit: .unit.code}], staff, modules: (.modules | length)}'
```

Expect Head of Department over CSC, a staff record, and 30 modules.

```bash
me hod_csc uba fr | jq '.roles[0] | {roleName, unit: .unit.name}'
```

Expect the French names: *Chef de département* and *Informatique*.

```bash
me student01 | jq '{displayName, roles: [.roles[].roleName], student, staff}'
```

Expect the Student role, matricule `24SC0001`, and no `staff`.

```bash
me sysadmin newu | jq '{institution, modules}'
```

Expect `"status": "onboarding"` and only the core modules M01–M04 and M30, until someone runs the set-up wizard for New University (`setup-wizard.md` says how to reset it).

Without a token → 401. With a suspended account → 403 `identity.account_disabled`.

## Set my language (PATCH /v1/me)

The body is `{"locale": "en" | "fr" | null}`. `null` goes back to the institution's default. The response is the same view as GET. Anyone signed in can change their own language, and each change is audited (`user.locale`). Saving the language already set changes nothing.

```bash
T=$(tok bursar); curl -s -X PATCH -H 'Host: uba.localhost' -H "Authorization: Bearer $T" -H 'Content-Type: application/json' localhost:8080/v1/me -d '{"locale":"fr"}' | jq '{locale, roles: [.roles[].roleName]}'
```

Expect `"locale": "fr"`. This response's names are still in English, because the request started before the change. From the next request on, the API answers this user in French when no `Accept-Language` is sent, error messages included. Run `me bursar | jq '.roles[0].roleName'` and expect *Économe*. Then:
- `{"locale":"de"}` or `{}` → 422.
- `{"locale":null}` → back to `"en"`, the institution's default.

The preference is kept in this API only. Keycloak's sign-in pages and emails keep their own language setting for now. For staff, the system administrator's staff edit (`PATCH /v1/staff/{userId}`) sets both.
