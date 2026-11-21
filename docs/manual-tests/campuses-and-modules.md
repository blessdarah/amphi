# Manual test: campuses and modules (A-01 steps 2 and 4)

Create campuses, put faculties and departments on them, and switch the modules a school bought on and off. The automated versions are `TestCampuses` and `TestModules` in `internal/server/itest/foundation/campus_test.go`. Domain rules are in `internal/foundation/campus/campus_test.go` and `internal/foundation/module/module_test.go`.

## Endpoints

| Method | Path | Who | Result |
|---|---|---|---|
| `POST` | `/v1/campuses` | System administrator | 201 |
| `GET` | `/v1/campuses?status=` | Anyone signed in | By code, with how many units each has |
| `GET` | `/v1/campuses/{id}` | Anyone signed in | One campus |
| `PATCH` | `/v1/campuses/{id}` | System administrator | Names, town, time zone |
| `POST` | `/v1/campuses/{id}/archive` | System administrator | Only with no units on it |
| `POST` | `/v1/campuses/{id}/reactivate` | System administrator | Archived → active |
| `POST` | `/v1/campuses/{id}/make-main` | System administrator | `{"version"}`: this campus becomes the main one |
| `GET` | `/v1/org-units/{unitId}/campuses` | Anyone signed in | The campuses a faculty, school or department is on |
| `PUT` | `/v1/org-units/{unitId}/campuses` | Registrar | Replaces the whole list |
| `GET` | `/v1/institution/modules` | Anyone signed in | All 30 modules, with `licensed` and `enabled` |
| `PUT` | `/v1/institution/modules/{code}` | System administrator | `{"enabled": true or false, "reason"?}` |

Campus rules:
- **Code:** 2 to 10 letters or digits, starting with a letter, stored in capitals, unique. An archived campus keeps its code.
- **Time zone:** an IANA name such as `Africa/Douala`. When left out, it is the institution's time zone. For now it is stored only: the calendar still uses the institution's time zone.
- A **unit can be on several campuses**. Only active units, and only active campuses, unless the unit is already on that campus.
- **Archiving** is refused while units are on the campus (`campus.in_use`, with `params.units`). An archived campus can't be edited (`campus.wrong_status`) until it is reactivated.
- A campus has a `version`, the same optimistic check as everywhere else.
- **Main campus:** one per school (`isMain`), the first one created. Its address prints on official documents. Another campus can be made main. The main campus can't be archived (`campus.is_main`).

Module rules:
- **Core modules** (M01–M04 and M30) are always on (`module.core`).
- **Licensed** means the school bought the module. We set that at provisioning; locally, `devtool licence` does it. The system administrator switches on **licensed** modules only (`module.not_licensed`).
- **Dependencies:** a module needs some others on first (`module.needs`), e.g. M18 Payments needs M17 Fees, which needs M06 Enrolment. A module can't go off while one that needs it is on (`module.needed_by`).
- **Switched off**, a module's endpoints answer **403 `module.disabled`**. Its data stays and comes back when the module is switched on again. Today only `GET /v1/me/fees` (M17) belongs to a non-core module. Every endpoint built later says which module it belongs to.
- Setting a module to the state it already has changes nothing. Each real switch is audited and sends `foundation.ModuleSwitched.v1`. It applies at once on the API instance that handled it, and within 60 seconds on the others.
- Schools that were already live when this was added keep every module on. The seed gives: `uba` everything, `inst` M06, M07, M17, M18 and M19, and `newu` everything licensed but nothing switched on.

## 1. Start the stack and get tokens

```bash
make dev
```

```bash
tok() { curl -s -d grant_type=password -d client_id=unisys-dev -d username=$1 -d password=password http://localhost:8081/realms/uba/protocol/openid-connect/token | jq -r .access_token; }
```

```bash
SA=$(tok sysadmin); REG=$(tok registrar); STU=$(tok student01)
```

```bash
api() { T=$1; shift; curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $T" -H 'Content-Type: application/json' "$@"; }
```

## 2. Campuses

```bash
api $STU localhost:8080/v1/campuses | jq '[.items[] | {code, town, units}]'
```

Expect BAMBILI (4 units) and BAMENDA (2 units).

```bash
api $REG -X POST localhost:8080/v1/campuses -d '{"code":"buea","nameEn":"Buea annex","nameFr":"Annexe de Buea","town":"Buea"}' | jq '{status, code}'
```

Expect 403: only the system administrator creates campuses.

```bash
B=$(api $SA -X POST localhost:8080/v1/campuses -d '{"code":"buea","nameEn":"Buea annex","nameFr":"Annexe de Buea","town":"Buea"}' | tee /dev/stderr | jq -r .id)
```

Expect `"code": "BUEA"`, `"timeZone": "Africa/Douala"` (the institution's), `"version": 1`. Then:
- The same code again → 409 `campus.code_taken`.
- `"timeZone": "Mars/Olympus"` → 422 `campus.invalid_time_zone`.
- `api $SA -X PATCH localhost:8080/v1/campuses/$B -d '{"version":1,"town":"Buea"}' | jq .version` → still `1`: nothing changed.

## 3. Put a faculty on campuses

```bash
ARTS=$(api $STU "localhost:8080/v1/faculties?q=FA&limit=100" | jq -r '.items[] | select(.code=="FA") | .id'); api $STU localhost:8080/v1/org-units/$ARTS/campuses | jq '[.campuses[].code]'
```

Expect `["BAMBILI", "BAMENDA"]`. Add Buea:

```bash
api $REG -X PUT localhost:8080/v1/org-units/$ARTS/campuses -d "{\"campusIds\":[\"$(api $STU localhost:8080/v1/campuses | jq -r '[.items[] | select(.code!="BUEA") | .id] | join("\",\"")')\",\"$B\"]}" | jq '[.campuses[].code]'
```

Expect all three. The system administrator doing the same gets 403: units belong to the registrar.

## 4. Archive a campus

```bash
api $SA -X POST localhost:8080/v1/campuses/$B/archive -d '{"version":1}' | jq '{status, code, params}'
```

Expect 409 `campus.in_use` with `"units": 1`. Take Arts off Buea, then archive:

```bash
api $REG -X PUT localhost:8080/v1/org-units/$ARTS/campuses -d "{\"campusIds\":[\"$(api $STU localhost:8080/v1/campuses | jq -r '[.items[] | select(.code!="BUEA") | .id] | join("\",\"")')\"]}" | jq '[.campuses[].code]'
```

```bash
api $SA -X POST localhost:8080/v1/campuses/$B/archive -d '{"version":1,"reason":"Annex closed"}' | jq '{status, version}'
```

Expect `"archived"`, version 2. Putting a unit on it now → 409 `campus.not_active`. `POST .../reactivate` with `{"version":2}` brings it back.

## 5. Modules

```bash
api $STU localhost:8080/v1/institution/modules | jq '[.items[] | select(.code=="M04" or .code=="M17" or .code=="M18") | {code, core, licensed, enabled, needs}]'
```

```bash
api $STU localhost:8080/v1/me/fees -o /dev/null -w '%{http_code}\n'
```

Expect `200`. Fees can't go off while Payments and Bursary need it:

```bash
api $SA -X PUT localhost:8080/v1/institution/modules/M17 -d '{"enabled":false}' | jq '{code, params}'
```

Expect `module.needed_by` with `["M18", "M19"]`. Switch them off in order:

```bash
for m in M18 M19 M17; do api $SA -X PUT localhost:8080/v1/institution/modules/$m -d '{"enabled":false,"reason":"Billing starts next year"}' | jq -c '{code, enabled}'; done
```

```bash
api $STU localhost:8080/v1/me/fees | jq '{status, code, params}'
```

Expect 403 `module.disabled` for M17. Then:
- Switching M18 on first → 409 `module.needs` `["M17"]`.
- Switching M01 off → 409 `module.core`. The registrar switching anything → 403.

Put everything back:

```bash
for m in M17 M18 M19; do api $SA -X PUT localhost:8080/v1/institution/modules/$m -d '{"enabled":true}' | jq -c '{code, enabled}'; done
```

The student's fees work again, with nothing lost.

## 6. Licences (provisioning)

```bash
APP_ENV=local go run ./cmd/devtool licence newu
```

It lists newu's modules: everything licensed, nothing on. `devtool licence inst M06 M07 M17` would make those three the only licensed ones. Modules not listed are switched off, and their data is kept. The API applies a licence change within 60 seconds.

## 7. Audit log

```bash
docker compose exec postgres psql -U postgres -d unisys -c "select action, entity_type, reason, created_at from audit_log where action like 'campus.%' or action like 'module.%' or action = 'orgunit.campuses' order by created_at desc limit 12;"
```

## Reset

```bash
docker compose exec postgres psql -U postgres -d unisys -c "delete from unit_campuses where campus_id in (select id from campuses where code = 'BUEA'); delete from campuses where code = 'BUEA';"
```
