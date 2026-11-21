# Manual test: staff accounts (M04)

Invite a staff member, see the invite arrive, let them sign in, then suspend, reactivate and deactivate them. The automated version is `TestStaffAccounts` in `internal/server/itest/foundation/staff_test.go`, which uses a fake identity provider. This guide uses the real one: Keycloak, with email going to Mailpit.

## Endpoints

| Method | Path | Who | Result |
|---|---|---|---|
| `POST` | `/v1/staff` | System administrator | 201, account `invited`, invite emailed |
| `GET` | `/v1/staff` | System admin, registrar, VC, Director of HR | Staff ordered by family name |
| `GET` | `/v1/staff/{userId}` | Same | One staff member |
| `PATCH` | `/v1/staff/{userId}` | System administrator | Edited; the login follows name, email and language changes |
| `POST` | `/v1/staff/{userId}/invite` | System administrator | A fresh 7-day link (invited accounts only) |
| `POST` | `/v1/staff/{userId}/suspend` | System administrator | Can't sign in; roles kept |
| `POST` | `/v1/staff/{userId}/reactivate` | System administrator | Can sign in again (also re-hires a deactivated account) |
| `POST` | `/v1/staff/{userId}/deactivate` | System administrator | Can't sign in; every role ended |

```
invite ──► invited ──first sign-in──► active ──suspend──► suspended
                                         ▲                    │
                                         └────reactivate──────┘
  any ──deactivate──► deactivated ──reactivate (re-hire)──► active
```

Rules (Admin Flows A-04, ADR-006):
- **One person, one account per school.** A re-hire gets their old account back with its history, never a new one.
- **Inviting:**
  - Creates the person, the account and a login at Keycloak. The username is the email address.
  - Keycloak then emails a link, valid for 7 days, to set a password and confirm the address. The email is in the person's language.
  - If the email can't be sent, the account still exists and the response says `"inviteSent": false`. Resend it.
- **The account becomes `active` at the person's first sign-in.**
- **An invited person can be given roles straight away** with `POST /v1/role-assignments`, using `userId`.
- **Unique per school:** the staff number and the email address (any letter case).
- **Suspending** stops sign-in but keeps their roles.
- **Deactivating** stops sign-in and **ends every current role assignment the same day**. It's refused (`role.last_holder`) if they are the last holder of a critical role. Reactivating doesn't bring roles back: grant them again.
- **Nobody suspends, reactivates or deactivates their own account** (`staff.self`).
- **If Keycloak doesn't answer:** 502 `staff.identity_provider_unavailable`, and nothing is changed.
- **Signing in with a suspended or deactivated account:** 403 `identity.account_disabled`.
- Every write needs the `version` you last read. Every change writes one audit row and one outbox event.

## 1. Start the stack

`.env` now has Keycloak admin access for the api (local only):

```
KEYCLOAK_ADMIN_URL=http://localhost:8081
KEYCLOAK_ADMIN_USERNAME=admin
KEYCLOAK_ADMIN_PASSWORD=admin
```

The realm files changed: email goes to Mailpit, and English and French are enabled. Recreate Keycloak once:

```bash
make dev
```

```bash
docker compose up -d --force-recreate idp
```

> If `docker` isn't on your PATH: this machine's Docker runtime is Kiri, at `/Applications/Kiri.app/Contents/Resources/bin/docker`.

Recreating Keycloak reloads the realms from their files, which deletes any logins created since. Accounts the api invited before that will have no login until you re-invite them.

```bash
tok() { curl -s -d grant_type=password -d client_id=unisys-dev -d username=$1 -d password=password \
  http://localhost:8081/realms/uba/protocol/openid-connect/token | jq -r .access_token; }
```

```bash
SYS=$(tok sysadmin); REG=$(tok registrar)
```

```bash
api() { local t=$1; shift; curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $t" -H 'Content-Type: application/json' "$@"; }
```

Open Mailpit at http://localhost:8025.

## 2. Staff list

```bash
api $REG "localhost:8080/v1/staff" | jq '.items[] | {staffNumber, familyName, givenNames, status, contract}'
```

The seeded staff have records: bursar, cashier, faculty officer, HODs, registrar, VC, Dean, Vice-Dean and system administrator. Filters: `status`, `contract`, `q` (name, email or start of a staff number), `limit`, `after=<next>`.

## 3. Invite someone

Use an address you'll recognise in Mailpit:

```bash
api $SYS -X POST localhost:8080/v1/staff -i -d '{"givenNames": "Brenda", "familyName": "Achu", "email": "brenda.achu@uba.cm", "staffNumber": "UBA/2026/0201", "contract": "part_time", "locale": "fr"}'
```

Expect `201`, `"status": "invited"`, `"inviteSent": true`, and `inviteExpiresAt` 7 days ahead. In Mailpit, an email to brenda.achu@uba.cm titled "Mettre à jour votre compte" (it's in French because `locale` is `fr`), from "University of Bamenda".

```bash
B=$(api $SYS "localhost:8080/v1/staff?q=Achu" | jq -r '.items[0].userId'); echo $B
```

Things that must fail:

| Try | Change | Expect |
|---|---|---|
| The registrar invites | `api $REG ...` | 403 `access.denied` |
| Same staff number | another email, same `staffNumber` | 409 `staff.staff_number_taken` |
| Same email, other case | `"email": "Brenda.Achu@UBA.cm"` | 409 `staff.email_taken` |
| Email Keycloak already has | a seeded student's login, `"student01@uba.localhost"`, with a new staff number | 409 `staff.login_taken` (it isn't a staff email, but the sign-in service has it) |
| Bad contract | `"contract": "intern"` | 422, `errors[0].location = body.contract` |
| Keycloak stopped | stop the idp container and invite | 502 `staff.identity_provider_unavailable`, nothing saved |

## 4. Give them a role before they accept

```bash
api $SYS -X POST localhost:8080/v1/role-assignments -d '{"userId": "'$B'", "role": "department_secretary", "scopeId": "d52b761e-f972-5749-9b05-0305deb2bc0d"}' | jq '{role, state}'
```

That makes them secretary of History while still `invited`.

## 5. Accept the invite and sign in

Open the link in the Mailpit email, set a password, and confirm. Then sign in with the email and that password:

```bash
BT=$(curl -s -d grant_type=password -d client_id=unisys-dev -d username=brenda.achu@uba.cm -d password='<the password you set>' http://localhost:8081/realms/uba/protocol/openid-connect/token | jq -r .access_token); api $BT localhost:8080/v1/roles -o /dev/null -w '%{http_code}\n'
```

Expect `200`. Now the account is `active`:

```bash
api $SYS localhost:8080/v1/staff/$B | jq '{status, activatedAt, version}'
```

If the link expired, `POST /v1/staff/$B/invite` with `{"version": N}` sends a fresh one. That only works while the account is still `invited`; once it's active you get 409 `staff.wrong_status`.

## 6. Edit

```bash
V=$(api $SYS localhost:8080/v1/staff/$B | jq .version); api $SYS -X PATCH localhost:8080/v1/staff/$B -d "{\"version\": $V, \"contract\": \"permanent\", \"phone\": \"+237 677 12 34 56\"}" | jq '{contract, phone, version}'
```

The phone is stored as `+237677123456`. Changing the email or names also updates the Keycloak login, so check in the Keycloak admin console (http://localhost:8081, admin / admin, realm `uba`, Users).

## 7. Suspend and reactivate

```bash
V=$(api $SYS localhost:8080/v1/staff/$B | jq .version); api $SYS -X POST localhost:8080/v1/staff/$B/suspend -d "{\"version\": $V, \"reason\": \"Investigation\"}" | jq .status
```

Her Keycloak login is now disabled, and a request with her old token gives 403 `identity.account_disabled`. Her History role is kept.

```bash
V=$(api $SYS localhost:8080/v1/staff/$B | jq .version); api $SYS -X POST localhost:8080/v1/staff/$B/reactivate -d "{\"version\": $V}" | jq .status
```

## 8. Deactivate (she left)

```bash
V=$(api $SYS localhost:8080/v1/staff/$B | jq .version); api $SYS -X POST localhost:8080/v1/staff/$B/deactivate -d "{\"version\": $V, \"reason\": \"Contract ended\"}" | jq '{status, rolesEnded, deactivatedAt}'
```

Expect `"status": "deactivated"` and `"rolesEnded": 1`. Her secretary role is now `revoked` (check `GET /v1/role-assignments?userId=$B`), her login is disabled, and editing her gives 409 `staff.deactivated`. A re-hire is `POST .../reactivate`, followed by granting her roles again.

Guard rails:
- The system administrator deactivating themselves gives 403 `staff.self`.
- Deactivating the only registrar gives 409 `role.last_holder`. Appoint another registrar first:

```bash
REGID=fb2763f5-86a1-5fc6-bcb9-d75d7c93ab98; V=$(api $SYS localhost:8080/v1/staff/$REGID | jq .version); api $SYS -X POST localhost:8080/v1/staff/$REGID/deactivate -d "{\"version\": $V}" | jq '{code, params}'
```

## 9. Audit log

```bash
docker compose exec postgres psql -U postgres -d unisys -c "select action, reason, created_at from audit_log where entity_type = 'staff' order by created_at desc limit 10;"
```

## Not built yet (from A-04)

- **Bulk import** of staff.
- **Handover of open items** before deactivating (marks sheets, approvals).
- **Accounts requested by an HOD.**
- **Phone-OTP sign-in** for visiting lecturers without email.
- **Merging duplicates** on staff number.

## Reset

```bash
docker compose down -v
```

```bash
make dev
```
