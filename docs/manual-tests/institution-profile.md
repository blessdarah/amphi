# Manual test: institution profile (M01 A)

Editing the institution's own profile and settings, as the seeded users, against your local stack.
The automated version of the same checks is `TestInstitutionProfileEdit` and
`TestInstitutionMatriculeFormatLocked` in `internal/server/itest/foundation/institution_profile_test.go`.

## Endpoints

| Method | Path | Who | Result |
|---|---|---|---|
| `GET` | `/v1/institution` | Anyone signed in at the school | Profile, settings, matricule format, `version`; go-live checklist while onboarding |
| `PATCH` | `/v1/institution` | Registrar (profile fields) · System administrator (settings) | Changed fields saved, `version` + 1 |
| `GET` | `/v1/institution/matricule-format/preview?format=` | Anyone signed in | Three sample matricules; nothing saved |

Who edits what (PRD Wave 0, M01 roles table):

| Group | Fields | Action | Role |
|---|---|---|---|
| Profile | `nameEn`, `nameFr`, `shortNameEn`, `shortNameFr`, `acronym`, `address`, `phone`, `email`, `website`, `brandColour`, `matriculeFormat` | `institution.profile.manage` | `registrar` |
| Settings | `defaultLocale`, `timeZone`, `currency` | `institution.settings.manage` | `system_admin` |

An edit that touches both groups needs both actions; nobody seeded holds both, so send two edits.

Rules:
- **Partial edit.** Only the fields you send change. `""` clears an optional field (short names, acronym, contact, brand colour). Names can't be empty.
- Values are **normalised**: trimmed, acronym upper-cased, brand colour lower-cased (`#1f4e79`), matricule format upper-cased.
- Every edit needs the `version` you last read (`0` until the profile is first edited); a stale one → 409 `conflict.stale_version`.
- An edit that **changes nothing** saves nothing: same `version`, no audit row, no event.
- Each saved edit writes one `audit_log` row (`institution.update`, before and after) and one `foundation.InstitutionProfileUpdated.v1` event listing the changed fields.
- Names, default language and time zone live on the platform's `tenants` row (changed through `update_current_tenant()`, migration 00011); this server forgets its cached tenant at once, other servers within a minute.
- **Currency** is `XAF` only for now (money is francs, `platform/money`).
- **Logo and signatories** (US-M01-03) are not editable yet: the logo waits for file uploads (ADR-011).

### Matricule format (US-M01-02, BR-FND-007)

Tokens: `{YY}`, `{YYYY}`, `{FAC}` (faculty or school code), `{PROG}` (programme code), `{SEQ:n}` (n = 3 to 8 digits). Other characters: `A`–`Z`, `0`–`9`, `-`, `/`, `.`. At most 40 characters.

A format needs **exactly one year token, `{FAC}`, and exactly one `{SEQ:n}`**: matricule sequences are kept per year of entry and faculty (`matricule_sequences`), so anything less could repeat a matricule. Otherwise 422 `institution.matricule_format_invalid` with `params.rule`:

| `rule` | Means |
|---|---|
| `empty`, `too_long` | Nothing, or more than 40 characters |
| `unknown_token` | `params.token` is not a token, e.g. `{X}` or an unclosed `{` |
| `bad_literal` | `params.token` is a character that isn't allowed (space, `_` …) |
| `seq_width` | `{SEQ:n}` with n outside 3–8 |
| `seq_missing`, `seq_repeated` | Not exactly one `{SEQ:n}` |
| `year_missing`, `year_repeated` | Not exactly one of `{YY}`, `{YYYY}` |
| `faculty_missing` | No `{FAC}` |

**It locks at the first enrolment.** Once a format is set and any student exists, changing it → 409 `institution.matricule_format_locked` (`matriculeFormatLocked: true` in `GET`). Setting a first format is always allowed (for schools whose students were migrated in). Sending the same format again, in any spelling, is not a change.

## 1. Start the stack and get tokens

There's a new login, `sysadmin` (system administrator) at uba and newu, so recreate Keycloak once to import it:

```bash
make dev
```

```bash
docker compose up -d --force-recreate idp
```

`make dev` migrates (adds `00011_institution_profile.sql`) and seeds. In another terminal:

```bash
tok() { curl -s -d grant_type=password -d client_id=unisys-dev -d username=$1 -d password=password \
  http://localhost:8081/realms/${2:-uba}/protocol/openid-connect/token | jq -r .access_token; }
```

```bash
REG=$(tok registrar); SYS=$(tok sysadmin); BUR=$(tok bursar)
```

```bash
api() { local t=$1; shift; curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $t" -H 'Content-Type: application/json' "$@"; }
```

## 2. Read the profile (uba)

```bash
api $BUR localhost:8080/v1/institution | jq '{nameEn, acronym, contact, matriculeFormat, matriculeFormatLocked, timeZone, currency, version}'
```

Seeded: acronym `UBA`, email `registrar@uba.localhost`, matricule format `{YY}{FAC}{SEQ:4}` (the seeded students hold `24SC0001`…), so `matriculeFormatLocked` is `true`. Note `version` (1 on a fresh seed):

```bash
V=$(api $BUR localhost:8080/v1/institution | jq .version)
```

## 3. The registrar edits the profile

```bash
api $REG -X PATCH localhost:8080/v1/institution -d "{\"version\":$V,\"shortNameEn\":\"UBa\",\"phone\":\"+237 222 00 00 00\",\"website\":\"https://uniba.cm\",\"brandColour\":\"#1F4E79\"}" | jq '{shortNameEn, contact, brandColour, version}'
```

Expect `brandColour` `#1f4e79` and `version` + 1. Send the same request again → 409 `conflict.stale_version`.

```bash
V=$((V+1))
```

The registrar can't change settings, the system administrator can't change the profile, and the bursar can't change either (all 403 `access.denied`):

```bash
api $REG -X PATCH localhost:8080/v1/institution -d "{\"version\":$V,\"timeZone\":\"Africa/Lagos\"}" | jq .code
```

```bash
api $SYS -X PATCH localhost:8080/v1/institution -d "{\"version\":$V,\"acronym\":\"XX\"}" | jq .code
```

```bash
api $BUR -X PATCH localhost:8080/v1/institution -d "{\"version\":$V,\"acronym\":\"XX\"}" | jq .code
```

Bad values → 422 `request.invalid` with `params.field`:

```bash
api $REG -X PATCH localhost:8080/v1/institution -d "{\"version\":$V,\"email\":\"not an email\"}" | jq '{code, params}'
```

## 4. The matricule format is locked at uba

```bash
api $REG -X PATCH localhost:8080/v1/institution -d "{\"version\":$V,\"matriculeFormat\":\"{YYYY}{FAC}{SEQ:5}\"}" | jq .code
```

Expect `institution.matricule_format_locked`. The same format in lower case is accepted and changes nothing (same `version`):

```bash
api $REG -X PATCH localhost:8080/v1/institution -d "{\"version\":$V,\"matriculeFormat\":\"{yy}{fac}{seq:4}\"}" | jq .version
```

## 5. Preview formats

```bash
api $BUR -G localhost:8080/v1/institution/matricule-format/preview --data-urlencode 'format=UBA{YY}-{FAC}-{SEQ:5}' --data-urlencode 'faculty=LAW' | jq
```

Expect `{"format":"UBA{YY}-{FAC}-{SEQ:5}","samples":["UBA26-LAW-00001","UBA26-LAW-00002","UBA26-LAW-00412"]}` (the year is this year in the school's time zone).

```bash
api $BUR -G localhost:8080/v1/institution/matricule-format/preview --data-urlencode 'format={YY}{SEQ:4}' | jq '{code, params}'
```

Expect `institution.matricule_format_invalid` with `params.rule` `faculty_missing`.

## 6. A school being set up (newu)

newu has no students and no profile yet (`version` 0, no format), so its registrar can set and change the format freely:

```bash
NREG=$(tok registrar newu); NSYS=$(tok sysadmin newu)
```

```bash
napi() { local t=$1; shift; curl -s -H 'Host: newu.localhost' -H "Authorization: Bearer $t" -H 'Content-Type: application/json' "$@"; }
```

```bash
napi $NREG -X PATCH localhost:8080/v1/institution -d '{"version":0,"acronym":"NU","matriculeFormat":"nu{yy}{fac}{seq:4}"}' | jq '{acronym, matriculeFormat, matriculeFormatLocked, version}'
```

```bash
napi $NREG -X PATCH localhost:8080/v1/institution -d '{"version":1,"matriculeFormat":"{YYYY}/{FAC}/{SEQ:4}"}' | jq '{matriculeFormat, version}'
```

The system administrator sets the default language to French; the next `GET` already shows it, and `name` follows the caller's language, not the default:

```bash
napi $NSYS -X PATCH localhost:8080/v1/institution -d '{"version":2,"defaultLocale":"fr","timeZone":"Africa/Douala"}' | jq '{defaultLocale, timeZone, version}'
```

These edits stay in your local database; `go run ./cmd/migrate reset` followed by `make dev` puts newu back to an empty profile.

## 7. Check the audit log and events

```bash
docker compose exec postgres psql -U postgres -d unisys -c "select a.action, a.entity_type, a.occurred_at from audit_log a join tenants t on t.id = a.tenant_id where t.slug = 'newu' and a.action = 'institution.update' order by a.occurred_at;"
```

```bash
docker compose exec postgres psql -U postgres -d unisys -c "select e.aggregate_seq, e.payload->'changed' from outbox_events e join tenants t on t.id = e.tenant_id where t.slug = 'newu' and e.type = 'foundation.InstitutionProfileUpdated.v1' order by e.aggregate_seq;"
```

Three edits → three audit rows and three events (seq 1, 2, 3), each listing its changed fields.
