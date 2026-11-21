# Manual test: faculties and schools (M01)

Every faculty endpoint, as the seeded users, against your local stack.
The automated version of the same checks is `TestFacultyCRUD` in
`internal/server/itest/foundation/faculties_test.go`.

## Endpoints

| Method | Path | Who | Result |
|---|---|---|---|
| `POST` | `/v1/faculties` | Registrar | 201: `active` while the school is being set up, otherwise `proposed` |
| `GET` | `/v1/faculties` | Anyone signed in at the school | Page of faculties and schools, ordered by code |
| `GET` | `/v1/faculties/{facultyId}` | Anyone signed in at the school | One faculty or school |
| `PATCH` | `/v1/faculties/{facultyId}` | Registrar | Renamed, or a new founding date or colour; `version` + 1 |
| `POST` | `/v1/faculties/{facultyId}/approve` | Vice-Chancellor | Status `active` |
| `POST` | `/v1/faculties/{facultyId}/refuse` | Vice-Chancellor | Status `refused` |
| `POST` | `/v1/faculties/{facultyId}/archive` | Registrar | Status `archived` |

As with departments, there is **no delete**: units are archived (State Machines §2.3).

The lifecycle:

```
propose (registrar) ──► proposed ──approve (VC)──► active ──archive (registrar)──► archived
                              └──refuse (VC, reason)──► refused
```

Rules:
- **What `POST /v1/faculties` creates depends on the school's status** (its tenant status):
  - **Onboarding** (being set up): the faculty is **active** straight away. Its structure already exists in real life, so there's nothing for the VC to decide. The audit log records the reason `initial setup: institution onboarding`.
  - **Live** (`active`): it's a structural change, so it's a **proposal** until the VC approves it (State Machines §2.3, Admin Flows A-03). No departments can be created under a proposal.
  The rule follows the school, not the request, so a live school can't skip approval.
- **Whoever proposed it can't approve or refuse it** (403 `orgunit.own_proposal`). This follows the project's separation-of-duties rules (BR-ACCESS-001, 003); in practice it matters when one person holds both roles.
- Refusing **needs a reason**. It goes to the audit log.
- A **refused** proposal never became a unit, so **its code can be proposed again**. Every other unit, archived ones included, keeps its code for good (BR-FND-001).
- A proposal can be renamed (to fix a typo before the VC looks at it). The code can't change.
- **Archiving is refused while the faculty has active departments or current students** (409 `orgunit.in_use` with `params.activeDepartments` and `params.currentStudents`). Archive or move them first. This applies BR-FND-002 one level up: a faculty's courses sit in its departments.
- Every write needs the `version` you last read. Every change writes one `audit_log` row and one `outbox_events` row.

## 1. Start the stack and get tokens

There are new logins (`vc` at uba, and the `newu` school's `registrar`), so recreate Keycloak once to import them:

```bash
make dev
```

```bash
docker compose up -d --force-recreate idp
```

`make dev` migrates (adds `00008_org_unit_proposals.sql`) and seeds. In another terminal:

```bash
tok() { curl -s -d grant_type=password -d client_id=unisys-dev -d username=$1 -d password=password \
  http://localhost:8081/realms/uba/protocol/openid-connect/token | jq -r .access_token; }
```

```bash
REG=$(tok registrar); VC=$(tok vc); STU=$(tok student01)
```

```bash
api() { local t=$1; shift; curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $t" -H 'Content-Type: application/json' "$@"; }
```

Seeded at **uba** (ids are deterministic):

| Unit | Code | Status | Id |
|---|---|---|---|
| Faculty of Science | `SC` | active, 2 departments | `5e4a5ffc-ab6d-5e93-acd1-70a79dbdc424` |
| Faculty of Arts | `FA` | active, 1 department (HIS) | `9c7b2d93-06b0-599f-8910-ea9aefc0e0b0` |
| Faculty of Medicine | `MED` | **proposed** by the registrar | `04301f67-05ae-501d-b39b-e412f222d2df` |

```bash
SC=5e4a5ffc-ab6d-5e93-acd1-70a79dbdc424; FA=9c7b2d93-06b0-599f-8910-ea9aefc0e0b0; MED=04301f67-05ae-501d-b39b-e412f222d2df
```

## 2. Set up a new school (onboarding)

The seed has a third school, **New University** (`newu`), in onboarding with no structure yet and one login, `registrar`. Load its structure:

```bash
NREG=$(curl -s -d grant_type=password -d client_id=unisys-dev -d username=registrar -d password=password http://localhost:8081/realms/newu/protocol/openid-connect/token | jq -r .access_token)
```

```bash
napi() { curl -s -H 'Host: newu.localhost' -H "Authorization: Bearer $NREG" -H 'Content-Type: application/json' "$@"; }
```

```bash
napi -X POST localhost:8080/v1/faculties -d '{"code": "SCI", "nameEn": "Faculty of Science", "nameFr": "Faculté des Sciences"}' | jq '{id, code, status, proposedBy}'
```

Expect `"status": "active"` and no `proposedBy`. Departments can go under it straight away:

```bash
SCI=$(napi localhost:8080/v1/faculties?q=SCI | jq -r '.items[0].id'); napi -X POST localhost:8080/v1/departments -d '{"facultyId": "'$SCI'", "code": "PHY", "nameEn": "Physics", "nameFr": "Physique"}' | jq '{code, status}'
```

When set-up is finished, the registrar takes the school live with `POST /v1/institution/go-live`. After that, a new faculty at `newu` is a **proposal**, like at uba. The full walk-through (spreadsheet imports, readiness checks, go-live) is in [school-setup.md](school-setup.md).

## 3. List and get (anyone signed in)

```bash
api $STU localhost:8080/v1/faculties | jq '.items[] | {code, name, type, status}'
```

Expect `FA`, `MED` (proposed), `SC`. Waiting for the VC:

```bash
api $STU "localhost:8080/v1/faculties?status=proposed" | jq '[.items[].code]'
```

Filters: `type=faculty|school`, `status=proposed|active|archived|refused`, `q` (code prefix or part of either name), `limit`, `after`. Add `-H 'Accept-Language: fr'` for French names.

## 4. The VC decides on the seeded proposal

Approve Medicine (it's at version 1 after a fresh seed):

```bash
api $VC -X POST localhost:8080/v1/faculties/$MED/approve -d '{"version": 1}' | jq '{status, decidedAt, version}'
```

Expect `"status": "active"`, a `decidedAt` time, `version: 2`. Then:
- Approve again → 409 `orgunit.not_proposed`.
- The registrar trying to approve → 403 `access.denied` (approving is the VC's job).
- Departments can now be created under it:

```bash
api $REG -X POST localhost:8080/v1/departments -d '{"facultyId": "'$MED'", "code": "SUR", "nameEn": "Surgery", "nameFr": "Chirurgie"}' | jq '{code, status}'
```

## 5. Propose a faculty (registrar)

```bash
api $REG -X POST localhost:8080/v1/faculties -i -d '{"code": "law", "nameEn": "Faculty of Law", "nameFr": "Faculté de Droit"}'
```

Expect `201 Created`, `"code": "LAW"`, `"type": "faculty"` (the default), `"status": "proposed"`, and `proposedBy` set to the registrar's user id. A school instead: add `"type": "school"`.

```bash
LAW=$(api $STU "localhost:8080/v1/faculties?q=LAW" | jq -r '.items[0].id'); echo $LAW
```

Things that must fail:

| Try | Change | Expect |
|---|---|---|
| Same code again | run the propose again | 409 `orgunit.code_taken` |
| A department's code | `"code": "CSC"` | 409 `orgunit.code_taken` |
| VC or student proposes | `api $VC ...` / `api $STU ...` | 403 `access.denied` |
| Bad code | `"code": "1L"` | 422 `orgunit.invalid_code` |
| Bad type | `"type": "department"` | 422 `request.invalid`, `errors[0].location = body.type` |
| Department under the proposal | `POST /v1/departments` with `"facultyId": "'$LAW'"` | 422 `orgunit.unknown_faculty` |

Rename it while it's still a proposal:

```bash
api $REG -X PATCH localhost:8080/v1/faculties/$LAW -d '{"version": 1, "nameEn": "Faculty of Law and Political Science"}' | jq '{nameEn, version}'
```

## 6. Refuse, then propose the code again

Refusing without a reason fails:

```bash
api $VC -X POST localhost:8080/v1/faculties/$LAW/refuse -d '{"version": 2}' | jq '{code, params}'
```

Expect 422 `request.invalid` with `params.field = reason`. With a reason:

```bash
api $VC -X POST localhost:8080/v1/faculties/$LAW/refuse -d '{"version": 2, "reason": "Not in this year’s strategic plan"}' | jq '{status, decidedAt}'
```

Expect `"status": "refused"`. A refused proposal can't be renamed (409 `orgunit.not_active`). The code is free again, so proposing `LAW` once more gives 201.

## 7. Archive

Arts still has an active department (History), so:

```bash
api $REG -X POST localhost:8080/v1/faculties/$FA/archive -d '{"version": 1}' | jq '{code, params}'
```

Expect `"orgunit.in_use"` with `"params": {"activeCourses": 0, "activeDepartments": 1}`. Archive History first (it owns no courses), then Arts:

```bash
HIS=d52b761e-f972-5749-9b05-0305deb2bc0d; api $REG -X POST localhost:8080/v1/departments/$HIS/archive -d '{"version": 1}' | jq .status
```

```bash
api $REG -X POST localhost:8080/v1/faculties/$FA/archive -d '{"version": 1, "reason": "Arts moved to the new School of Humanities"}' | jq '{status, archivedAt, version}'
```

Expect `"status": "archived"`, `version: 2`. A proposal can't be archived (409 `orgunit.not_active`): refuse it instead.

## 8. Separation of duties (optional)

To see `orgunit.own_proposal`, give the registrar the VC role too, propose as the registrar, then approve as the registrar:

```bash
docker compose exec postgres psql -U postgres -d unisys -c "insert into role_assignments (id, tenant_id, user_id, role, scope_type, valid_from, granted_by) select gen_random_uuid(), id, 'fb2763f5-86a1-5fc6-bcb9-d75d7c93ab98', 'vice_chancellor', 'institution', now(), 'fb2763f5-86a1-5fc6-bcb9-d75d7c93ab98' from tenants where slug = 'uba';"
```

(`fb2763f5-…` is the seeded registrar's user id.)

Roles are read on every request, so the same `REG` token works. Propose a faculty as `$REG`, then approve it as `$REG`: expect 403 `orgunit.own_proposal`. The VC (`$VC`) can still approve it.

## 9. Audit log

```bash
docker compose exec postgres psql -U postgres -d unisys -c "select action, reason, created_at from audit_log where entity_type = 'org_unit' order by created_at desc limit 10;"
```

Expect `orgunit.propose`, `orgunit.edit`, `orgunit.approve`, `orgunit.refuse` and `orgunit.archive` rows.

## Reset

```bash
docker compose down -v
```

```bash
make dev
```

Keycloak keeps no data between containers, so it reimports the realms on the way up.
