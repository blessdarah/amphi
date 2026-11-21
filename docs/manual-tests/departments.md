# Manual test: departments (M01) CRUD

Every department endpoint, as the seeded users, against your local stack.
The automated version of the same checks is `TestDepartmentCRUD` in
`internal/server/itest/foundation/departments_test.go`.

## Endpoints

| Method | Path | Who | Result |
|---|---|---|---|
| `POST` | `/v1/departments` | Registrar | 201 + `Location` header |
| `GET` | `/v1/departments` | Anyone signed in at the school | Page of departments, ordered by code |
| `GET` | `/v1/departments/{departmentId}` | Anyone signed in at the school | One department |
| `PATCH` | `/v1/departments/{departmentId}` | Registrar | Renamed department, or a new founding date or colour; `version` + 1 |
| `POST` | `/v1/departments/{departmentId}/move` | Registrar | Under another faculty, only while the school is onboarding ([structure.md](structure.md)) |
| `POST` | `/v1/departments/{departmentId}/archive` | Registrar | Archived department |

There is **no delete**. Org units are archived, never deleted (State Machines §2.3): students, results and documents keep pointing at them, and their codes stay reserved.

Rules (PRD Wave 0 §B · BR-FND-001 to 003):
- A department is created **active** under an existing, active **faculty or school**. No approval is needed for that. While the school is onboarding, the system administrator can create, edit, move and archive departments too ([structure.md](structure.md)); once live, moving a department is a dated change for the VC (BR-FND-003), not built yet.
- **Codes are unique across the whole institution** (BR-FND-001): a department can't reuse a faculty's code, or an archived unit's code. Codes are 2 to 8 letters or digits, starting with a letter, upper-cased for you.
- The **code can't change**. Names can: documents issued before keep the old name.
- **Archiving is refused while the department owns active courses** (BR-FND-002): retire them first. The error carries `params.activeCourses`.
- An archived department can't be renamed, and no new courses can be created in it.
- **Moving a department to another faculty** is a dated change approved by the VC (BR-FND-003). It isn't part of these endpoints yet.
- Every write needs the `version` you last read (409 `conflict.stale_version` if it changed meanwhile). Every change writes one `audit_log` row and one `outbox_events` row.

## 1. Start the stack and get tokens

```bash
make dev
```

`make dev` migrates (adds `00007_org_units.sql`) and seeds. The logins are the same as for the course bank, so Keycloak doesn't need recreating. Then, in another terminal:

```bash
tok() { curl -s -d grant_type=password -d client_id=unisys-dev -d username=$1 -d password=password \
  http://localhost:8081/realms/uba/protocol/openid-connect/token | jq -r .access_token; }
```

```bash
REG=$(tok registrar); HOD=$(tok hod_csc); STU=$(tok student01)
```

```bash
api() { local t=$1; shift; curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $t" -H 'Content-Type: application/json' "$@"; }
```

Seeded at **uba** (ids are deterministic, so they stay the same after every reseed):

| Unit | Type | Code | Id | Courses |
|---|---|---|---|---|
| Faculty of Science | faculty | `SC` | `5e4a5ffc-ab6d-5e93-acd1-70a79dbdc424` | |
| Faculty of Arts | faculty | `FA` | `9c7b2d93-06b0-599f-8910-ea9aefc0e0b0` | |
| Computer Science | department (SC) | `CSC` | `f96e802b-7747-591c-ae7f-24c527f20d21` | 3 active, 1 retired |
| Mathematics | department (SC) | `MAT` | `4f955268-c330-5f12-9490-22a5dc6b9529` | 1 active |
| History | department (FA) | `HIS` | `d52b761e-f972-5749-9b05-0305deb2bc0d` | none |

```bash
SC=5e4a5ffc-ab6d-5e93-acd1-70a79dbdc424; FA=9c7b2d93-06b0-599f-8910-ea9aefc0e0b0; CSC=f96e802b-7747-591c-ae7f-24c527f20d21; MAT=4f955268-c330-5f12-9490-22a5dc6b9529; HIS=d52b761e-f972-5749-9b05-0305deb2bc0d
```

## 2. List and get (anyone signed in)

```bash
api $STU localhost:8080/v1/departments | jq '.items[] | {code, name, facultyId, status}'
```

Expect `CSC`, `HIS`, `MAT` in that order. Only the Faculty of Science's, in French:

```bash
api $STU -H 'Accept-Language: fr' "localhost:8080/v1/departments?facultyId=$SC" | jq '.items[] | {code, name}'
```

Expect `Informatique` and `Mathématiques`. Paging works as for courses (`limit`, then `after=<nextAfter>`).

A faculty is not a department:

```bash
api $STU localhost:8080/v1/departments/$SC | jq .code
```

Expect `"orgunit.not_found"`.

## 3. Create (registrar)

```bash
api $REG -X POST localhost:8080/v1/departments -i -d '{"facultyId": "'$SC'", "code": "phy", "nameEn": "Physics", "nameFr": "Physique"}'
```

Expect `201 Created`, `Location: /v1/departments/<id>`, `"code": "PHY"`, `"status": "active"`, `"version": 1`.

```bash
PHY=$(api $STU "localhost:8080/v1/departments?q=PHY" | jq -r '.items[0].id'); echo $PHY
```

Things that must fail:

| Try | Change | Expect |
|---|---|---|
| Same code again | run the create again | 409 `orgunit.code_taken` |
| A faculty's code | `"code": "SC"` | 409 `orgunit.code_taken` |
| HOD or student creates | `api $HOD ...` / `api $STU ...` | 403 `access.denied` |
| A department as parent | `"facultyId": "'$CSC'"` | 422 `orgunit.unknown_faculty` |
| Unknown parent | `"facultyId": "00000000-0000-0000-0000-000000000001"` | 422 `orgunit.unknown_faculty` |
| Bad code | `"code": "1AB"` | 422 `orgunit.invalid_code` |
| Blank name | `"nameEn": ""` | 422 `request.invalid`, `errors[0].location = body.nameEn` |

The new department joins the tree straight away, so courses can be created in it:

```bash
api $REG -X POST localhost:8080/v1/courses -d '{"departmentId": "'$PHY'", "code": "PHY101", "titleEn": "Mechanics", "titleFr": "Mécanique", "credits": 6, "hours": {"lecture": 30, "tutorial": 15, "practical": 15}, "weighting": {"ca": 30, "exam": 70}}' | jq '{code, status, version}'
```

## 4. Rename

```bash
api $REG -X PATCH localhost:8080/v1/departments/$PHY -d '{"version": 1, "nameEn": "Physics and Astronomy"}' | jq '{nameEn, nameFr, version}'
```

Expect the new English name, the French one unchanged, `version: 2`. Repeat with `"version": 1` for 409 `conflict.stale_version`. Sending `"code"` is rejected with 422: it isn't an editable field.

## 5. Archive

PHY now owns an active course, so archiving is refused:

```bash
api $REG -X POST localhost:8080/v1/departments/$PHY/archive -d '{"version": 2}' | jq '{code, params}'
```

Expect `"orgunit.in_use"` with `"params": {"activeCourses": 1}`. MAT gives the same (1 active course).

Retire the course, then archive again:

```bash
C=$(api $STU "localhost:8080/v1/courses?q=PHY101" | jq -r '.items[0].id'); api $REG -X POST localhost:8080/v1/courses/$C/retire -d '{"version": 1}' | jq .status
```

```bash
api $REG -X POST localhost:8080/v1/departments/$PHY/archive -d '{"version": 2, "reason": "Merged into the new School of Physics"}' | jq '{status, archivedAt, version}'
```

Expect `"status": "archived"`, an `archivedAt` time, `version: 3`. History owns no courses, so it archives straight away (use its current `version`, 1 after a fresh seed).

After archiving:
- Rename → 409 `orgunit.not_active`.
- Create a course with `"departmentId": "'$PHY'"` → 422 `course.unknown_department`.
- Create a new department with code `PHY` → 409 `orgunit.code_taken`: the code stays reserved.
- `?status=archived` lists it; it still shows in a plain list.

## 6. Check the tree, audit log and events

```bash
docker compose exec postgres psql -U postgres -d unisys -c "select u.code, c.depth, a.code as ancestor from org_closure c join org_units u on u.id = c.descendant_id join org_units a on a.id = c.ancestor_id where u.code = 'PHY';"
```

Expect two rows: PHY → PHY at depth 0, and SC → PHY at depth 1. This is what lets a Dean's faculty-scoped role cover the new department.

```bash
docker compose exec postgres psql -U postgres -d unisys -c "select action, reason, created_at from audit_log where entity_type = 'org_unit' order by created_at desc limit 10;"
```

## Reset

Codes of archived units stay reserved, so each run of this guide needs a new code (`PHY`, `PHZ`, …), or a fresh database. To start from a clean, seeded database (this deletes the local database and stored files):

```bash
docker compose down -v
```

```bash
make dev
```
