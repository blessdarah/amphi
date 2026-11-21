# Manual test: course bank (M03) CRUD

Every course bank endpoint, as the seeded users, against your local stack.
The automated version of the same checks is `TestCourseCRUD` in
`internal/server/itest/foundation/courses_test.go`.

## Endpoints

| Method | Path | Who | Result |
|---|---|---|---|
| `POST` | `/v1/courses` | HOD of the course's department, or registrar | 201 + `Location` header |
| `GET` | `/v1/courses` | Anyone signed in at the school | Page of courses, ordered by code |
| `GET` | `/v1/courses/{courseId}` | Anyone signed in at the school | One course |
| `PATCH` | `/v1/courses/{courseId}` | HOD of the department, or registrar | Edited course, `version` + 1 |
| `POST` | `/v1/courses/{courseId}/retire` | HOD of the department, or registrar | Retired course |
| `DELETE` | `/v1/courses/{courseId}?version=N` | HOD of the department, or registrar | 204 |

Rules (PRD Wave 0 · State Machines §2.4):
- A course is **active** from creation. It can be **retired** (stays on old transcripts) or **deleted**.
- Only **active** courses can be edited, retired or deleted.
- **Codes are never reused**, even after a delete: `CSC301`, `csc 301` and `CSC-301` are the same code.
- **CA + exam weighting must total 100.**
- Once a curriculum uses a course, credits and weighting change only through an approved change (BR-FND-013), and it can only be retired, not deleted. Curricula (M02) don't exist yet, so today every course counts as unused.
- Every write needs the `version` you last read. If someone changed the course since, you get **409 `conflict.stale_version`**: reload and retry.
- Every change writes one `audit_log` row and one `outbox_events` row in the same transaction.

## 1. Start the stack

The seed and the Keycloak realm files gained three logins, so recreate Keycloak once to import them:

```bash
make dev
```

```bash
docker compose up -d --force-recreate idp
```

`make dev` migrates (adds `00006_courses.sql`) and seeds. Wait about 20 seconds for Keycloak to start.

Seeded at **uba** (password `password` for all):

| Login | Role | Can manage |
|---|---|---|
| `hod_csc` | HOD, Computer Science | CSC courses |
| `hod_mat` | HOD, Mathematics | MAT courses |
| `registrar` | Registrar | every course |
| `student01` | Student | nothing (read only) |

Seeded courses: `CSC201`, `CSC202`, `CSC301` (active), `CSC199` (retired), `MAT101` (active).

Department ids at uba (deterministic, so they stay the same after every reseed):

| Department | Id |
|---|---|
| Computer Science (CSC) | `f96e802b-7747-591c-ae7f-24c527f20d21` |
| Mathematics (MAT) | `4f955268-c330-5f12-9490-22a5dc6b9529` |

## 2. Get tokens

A small shell function, so each command stays short. Tokens last 15 minutes.

```bash
tok() { curl -s -d grant_type=password -d client_id=unisys-dev -d username=$1 -d password=password \
  http://localhost:8081/realms/uba/protocol/openid-connect/token | jq -r .access_token; }
```

```bash
HOD=$(tok hod_csc); MATHOD=$(tok hod_mat); REG=$(tok registrar); STU=$(tok student01)
```

```bash
api() { local t=$1; shift; curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $t" -H 'Content-Type: application/json' "$@"; }
```

Then `api $HOD localhost:8080/v1/courses` calls the API as `hod_csc`.

## 3. List and search (anyone signed in)

```bash
api $STU localhost:8080/v1/courses | jq '.items[] | {code, title, status, departmentId}'
```

Expect the five seeded courses ordered by code. Save the department ids:

```bash
CSC=f96e802b-7747-591c-ae7f-24c527f20d21; MAT=4f955268-c330-5f12-9490-22a5dc6b9529
```

Filters and paging:

```bash
api $STU "localhost:8080/v1/courses?departmentId=$CSC&status=active&limit=2" | jq '{codes: [.items[].code], nextAfter}'
```

Expect `["CSC201","CSC202"]` and `"nextAfter": "CSC202"`. Next page:

```bash
api $STU "localhost:8080/v1/courses?departmentId=$CSC&status=active&limit=2&after=CSC202" | jq '[.items[].code]'
```

Search matches a code prefix or part of either title. In French:

```bash
api $STU -H 'Accept-Language: fr' "localhost:8080/v1/courses?q=donn" | jq '.items[] | {code, title}'
```

Expect `CSC201` and `CSC301` with French titles.

## 4. Create

As `hod_csc`, in their own department:

```bash
api $HOD -X POST localhost:8080/v1/courses -i -d '{
  "departmentId": "'$CSC'", "code": "csc 310", "titleEn": "Compilers", "titleFr": "Compilation",
  "credits": 6, "hours": {"lecture": 30, "tutorial": 15, "practical": 15}, "weighting": {"ca": 30, "exam": 70}
}'
```

Expect `201 Created`, a `Location: /v1/courses/<id>` header, `"code": "CSC310"`, `"status": "active"`, `"version": 1`, `"language": "en"` (the default). Save the id:

```bash
ID=$(api $STU "localhost:8080/v1/courses?q=CSC310" | jq -r '.items[0].id'); echo $ID
```

Things that must fail:

| Try | Command change | Expect |
|---|---|---|
| Same code again | run the create again (even as `$REG`) | 409 `course.code_taken` |
| Student creates | `api $STU ...` | 403 `access.denied` |
| HOD of another department | `api $MATHOD ...` with `$CSC` | 403 `access.denied` |
| Weighting not 100 | `"weighting": {"ca": 50, "exam": 70}` | 422 `request.invalid`, `params.field = weighting` |
| Credits out of range | `"credits": 40` | 422, `errors[0].location = body.credits` |
| Bad code | `"code": "12345"` | 422 `course.invalid_code` |
| Unknown department (as registrar) | `"departmentId": "00000000-0000-0000-0000-000000000001"` | 422 `course.unknown_department` |

## 5. Get one

```bash
api $STU localhost:8080/v1/courses/$ID | jq '{code, title, version, status}'
```

From another school, the course doesn't exist (row-level security):

```bash
curl -s -H 'Host: inst.localhost' -H "Authorization: Bearer $(curl -s -d grant_type=password -d client_id=unisys-dev -d username=student01 -d password=password http://localhost:8081/realms/inst/protocol/openid-connect/token | jq -r .access_token)" localhost:8080/v1/courses/$ID | jq .code
```

Expect `"course.not_found"`.

## 6. Update (send only what changes, plus `version`)

```bash
api $HOD -X PATCH localhost:8080/v1/courses/$ID -d '{"version": 1, "titleEn": "Compiler Construction", "credits": 5}' | jq '{titleEn, titleFr, credits, version}'
```

Expect the new English title, the French title unchanged, `credits: 5`, `version: 2`.

Send `version: 1` again (someone else's stale copy):

```bash
api $REG -X PATCH localhost:8080/v1/courses/$ID -d '{"version": 1, "titleEn": "Late edit"}' | jq '{status, code, title}'
```

Expect 409 `conflict.stale_version`, "This record changed. Reload and try again".

`hod_mat` can't edit a CSC course: 403.

## 7. Retire

```bash
api $HOD -X POST localhost:8080/v1/courses/$ID/retire -d '{"version": 2, "reason": "Merged into CSC301"}' | jq '{status, retiredAt, version}'
```

Expect `"status": "retired"`, a `retiredAt` time, `version: 3`. Now it can't be edited:

```bash
api $HOD -X PATCH localhost:8080/v1/courses/$ID -d '{"version": 3, "titleEn": "x"}' | jq .code
```

Expect `"course.not_active"`. Retired courses still show in the list with `status=retired`.

## 8. Delete

Create a throwaway course, then delete it:

```bash
api $REG -X POST localhost:8080/v1/courses -d '{"departmentId": "'$CSC'", "code": "CSC399", "titleEn": "Temp", "titleFr": "Temp", "credits": 2, "hours": {"lecture": 10, "tutorial": 0, "practical": 0}, "weighting": {"ca": 40, "exam": 60}}' | jq '{id, version}'
```

```bash
TMP=$(api $STU "localhost:8080/v1/courses?q=CSC399" | jq -r '.items[0].id'); api $REG -X DELETE "localhost:8080/v1/courses/$TMP?version=1" -o /dev/null -w '%{http_code}\n'
```

Expect `204`. Then:
- `GET /v1/courses/$TMP` → 404 `course.not_found`.
- Creating `CSC399` again → 409 `course.code_taken`, because codes are never reused.
- Deleting a retired course → 409 `course.not_active`.

## 9. Check the audit log and events

```bash
docker compose exec postgres psql -U postgres -d unisys -c "select action, entity_id, reason, created_at from audit_log where entity_type = 'course' order by created_at desc limit 10;"
```

```bash
docker compose exec postgres psql -U postgres -d unisys -c "select type, aggregate_seq, payload from outbox_events where type like 'foundation.Course%' order by occurred_at desc limit 10;"
```

Expect one row of each per create, update, retire and delete.

## Or use the docs page

Open `http://uba.localhost:8080/docs`, pick an operation under **foundation**, paste a token as the Bearer value, and use **Send API Request**.

## Reset

`make seed` restores missing seeded courses but keeps the ones you created, and deleted codes stay reserved. To start from a clean, seeded database (this deletes the local database and stored files):

```bash
docker compose down -v
```

```bash
make dev
```
