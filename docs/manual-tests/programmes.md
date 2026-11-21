# Manual test: programmes (M02)

Every programme endpoint, as the seeded users, against your local stack.
The automated versions are `TestProgrammeCRUD` and `TestImportProgrammes` in
`internal/server/itest/foundation/programmes_test.go`.

## Endpoints

| Method | Path | Who | Result |
|---|---|---|---|
| `POST` | `/v1/programmes` | HOD of the department, or the faculty's Vice-Dean for programmes | 201, status `draft` (`active` while the school is onboarding) |
| `GET` | `/v1/programmes` | Anyone signed in | Page of programmes, ordered by code |
| `GET` | `/v1/programmes/{id}` | Anyone signed in | One programme, with options and contributing departments |
| `PATCH` | `/v1/programmes/{id}` | HOD or Vice-Dean for programmes | Edited, `version` + 1 |
| `DELETE` | `/v1/programmes/{id}?version=N` | HOD or Vice-Dean for programmes | 204, drafts only |
| `POST` | `/v1/programmes/{id}/activate` | Dean of the faculty | Draft → active, or closed → active (reopen) |
| `POST` | `/v1/programmes/{id}/close` | Dean of the faculty | Active → closed to new intake |
| `POST` | `/v1/programmes/{id}/retire` | Dean of the faculty | Active or closed → retired |
| `POST` | `/v1/programmes/import` | HOD or Vice-Dean for programmes | Programmes from a spreadsheet |
| `GET` | `/v1/programmes/import/template` | Anyone signed in | CSV with the columns and an example row |

The roles follow the PRD's M02 table: the HOD and the Vice-Dean for programmes edit, the Dean approves, and the registrar and everyone else only read.

```
create ──► draft ──activate (Dean)──► active ──close (Dean)──► closed ──retire (Dean)──► retired
   │                                     ▲                       │
   │ delete (drafts only)                └───activate (reopen)───┘
   ▼                                     active ──retire (Dean)──► retired
 gone
```

Rules:
- **Fields:**
  - a code like `BSC-CSC`: letters and digits in up to four parts joined by hyphens, unique in the institution;
  - names and qualification in English and French;
  - cycle: `licence`, `master` or `doctorat`;
  - levels (1–8) and total credits (1–600);
  - mode: `full_time`, `part_time`, `evening` or `distance`;
  - optional minimum and maximum credits per semester;
  - options, each chosen from a given level;
  - contributing departments: other active departments that supply courses.
- **While it's a draft** everything can change. **Once it's active**, the structure is fixed: cycle, levels, total credits, semester credit limits and options (409 `programme.structure_locked`). Names, qualification, mode and contributing departments can still change. The code never changes.
- **Retire** is refused while students are still studying in it, meaning active, deferred or suspended students (409 `programme.has_students` with `params.currentStudents`).
- **Delete** only works on drafts. A deleted draft's code can be used again. Retired programmes keep theirs.
- An action in the wrong status gives 409 `programme.wrong_status` with `params.status` and `params.allowed`.
- **A department can't be archived while it owns a programme that isn't retired** (BR-FND-002, `params.openProgrammes`).
- Every write needs the `version` you last read. Every change writes one audit row and one outbox event.

## 1. Start the stack and get tokens

There are new logins (`dean_sc`, `vdp_sc`), so recreate Keycloak once to import them:

```bash
make dev
```

```bash
docker compose up -d --force-recreate idp
```

`make dev` migrates (adds `00010_programmes.sql`) and seeds. In another terminal:

```bash
tok() { curl -s -d grant_type=password -d client_id=unisys-dev -d username=$1 -d password=password \
  http://localhost:8081/realms/uba/protocol/openid-connect/token | jq -r .access_token; }
```

```bash
VDP=$(tok vdp_sc); HOD=$(tok hod_csc); MHOD=$(tok hod_mat); DEAN=$(tok dean_sc); REG=$(tok registrar); STU=$(tok student01)
```

```bash
api() { local t=$1; shift; curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $t" -H 'Content-Type: application/json' "$@"; }
```

Seeded at **uba**:

| Login | Role | Can |
|---|---|---|
| `vdp_sc` | Vice-Dean for programmes, Faculty of Science | Edit programmes of CSC and MAT |
| `hod_csc` | HOD, Computer Science | Edit CSC programmes |
| `hod_mat` | HOD, Mathematics | Edit MAT programmes |
| `dean_sc` | Dean, Faculty of Science | Approve, close and retire its programmes |
| `registrar`, `student01` | | Read only |

| Programme | Status | Notes |
|---|---|---|
| `BSC-CSC` BSc Computer Science | active | The programme the 50 seeded students follow; MAT contributes; max 36 credits per semester |
| `MSC-CSC` MSc Computer Science | draft | Has an `AI` option from level 2 |

```bash
CSC=f96e802b-7747-591c-ae7f-24c527f20d21; MAT=4f955268-c330-5f12-9490-22a5dc6b9529
```

## 2. List and get

```bash
api $STU localhost:8080/v1/programmes | jq '.items[] | {code, name, status, cycle, levels, totalCredits}'
```

Filters: `departmentId`, `status`, `cycle`, `q` (code prefix or part of either name), `limit`, `after`.

```bash
MSC=$(api $STU "localhost:8080/v1/programmes?q=MSC-CSC" | jq -r '.items[0].id'); api $STU localhost:8080/v1/programmes/$MSC | jq '{code, status, options, contributingDepartmentIds, version}'
```

Lists return `options` and `contributingDepartmentIds` empty. Getting one programme fills them.

## 3. Create (HOD or Vice-Dean)

```bash
api $VDP -X POST localhost:8080/v1/programmes -i -d '{
  "departmentId": "'$CSC'", "code": "bsc rob", "nameEn": "BSc Robotics", "nameFr": "Licence en Robotique",
  "cycle": "licence", "qualificationEn": "Bachelor of Science", "qualificationFr": "Licence en Sciences",
  "levels": 3, "totalCredits": 180, "maxSemesterCredits": 36,
  "contributingDepartmentIds": ["'$MAT'"],
  "options": [{"code": "ai", "nameEn": "Artificial Intelligence", "nameFr": "Intelligence artificielle", "fromLevel": 3}]
}'
```

Expect `201`, `"code": "BSC-ROB"`, `"status": "draft"`, `"mode": "full_time"` (the default), and the option code upper-cased (`AI`).

```bash
ROB=$(api $STU "localhost:8080/v1/programmes?q=BSC-ROB" | jq -r '.items[0].id'); echo $ROB
```

Things that must fail:

| Try | Change | Expect |
|---|---|---|
| Registrar, Dean or student creates | `api $REG` / `$DEAN` / `$STU` | 403 `access.denied` |
| HOD of another department | `api $MHOD ...` with `$CSC` | 403 |
| Same code again | run it again | 409 `programme.code_taken` |
| Owner listed as contributor | `"contributingDepartmentIds": ["'$CSC'"]` | 422, `params.field = contributingDepartmentIds` |
| Unknown contributor | `["00000000-0000-0000-0000-000000000001"]` | 422 `programme.unknown_department` |
| Option from a level the programme doesn't have | `"fromLevel": 4` | 422, `params.field = options.fromLevel` |
| Min above max | `"minSemesterCredits": 40, "maxSemesterCredits": 36` | 422 |
| Bad cycle | `"cycle": "hnd"` | 422 `request.invalid`, `errors[0].location = body.cycle` |

## 4. Edit while it's a draft

```bash
api $HOD -X PATCH localhost:8080/v1/programmes/$ROB -d '{"version": 1, "levels": 4, "totalCredits": 240}' | jq '{levels, totalCredits, version}'
```

Options and contributing departments are replaced as a whole list when you send them. `"clearSemesterCredits": true` goes back to the default limits.

## 5. The Dean approves

The HOD can't approve (403). The Dean can:

```bash
api $DEAN -X POST localhost:8080/v1/programmes/$ROB/activate -d '{"version": 2}' | jq '{status, activatedAt, version}'
```

Now the structure is locked:

```bash
api $HOD -X PATCH localhost:8080/v1/programmes/$ROB -d '{"version": 3, "levels": 3}' | jq .code
```

Expect `"programme.structure_locked"`. A rename still works:

```bash
api $HOD -X PATCH localhost:8080/v1/programmes/$ROB -d '{"version": 3, "nameEn": "BSc Robotics and AI"}' | jq '{nameEn, version}'
```

Deleting it now gives 409 `programme.wrong_status`: once it has been active, close or retire it instead.

## 6. Close, reopen, retire

```bash
api $DEAN -X POST localhost:8080/v1/programmes/$ROB/close -d '{"version": 4, "reason": "No intake in 2027"}' | jq '{status, closedAt}'
```

```bash
api $DEAN -X POST localhost:8080/v1/programmes/$ROB/activate -d '{"version": 5}' | jq .status
```

```bash
api $DEAN -X POST localhost:8080/v1/programmes/$ROB/retire -d '{"version": 6, "reason": "Replaced"}' | jq '{status, retiredAt}'
```

It has no students, so it retires. The seeded BSc can't be retired:

```bash
BSC=$(api $STU "localhost:8080/v1/programmes?q=BSC-CSC" | jq -r '.items[0].id'); V=$(api $STU localhost:8080/v1/programmes/$BSC | jq .version); api $DEAN -X POST localhost:8080/v1/programmes/$BSC/retire -d "{\"version\": $V}" | jq '{code, params}'
```

Expect `"programme.has_students"` with `"currentStudents": 50` (or however many are active).

## 7. Delete a draft

```bash
V=$(api $STU localhost:8080/v1/programmes/$MSC | jq .version); api $HOD -X DELETE "localhost:8080/v1/programmes/$MSC?version=$V" -o /dev/null -w '%{http_code}\n'
```

Expect `204`. Its code `MSC-CSC` can now be used again.

## 8. Departments that own programmes can't be archived

Computer Science owns `BSC-CSC`, so archiving it is refused with `params.openProgrammes` (and `activeCourses`):

```bash
V=$(api $STU localhost:8080/v1/departments/$CSC | jq .version); api $REG -X POST localhost:8080/v1/departments/$CSC/archive -d "{\"version\": $V}" | jq '{code, params}'
```

## 9. Import

```bash
api $STU localhost:8080/v1/programmes/import/template
```

```bash
printf 'department_code,code,name_en,name_fr,cycle,qualification_en,qualification_fr,levels,total_credits,mode,max_semester_credits\nCSC,BSC-DS,BSc Data Science,Licence en Science des données,licence,Bachelor of Science,Licence en Sciences,3,180,,36\nMAT,BSC-STA,BSc Statistics,Licence en Statistique,licence,Bachelor of Science,Licence en Sciences,3,180,evening,\n' > programmes.csv
```

As `hod_csc`, the MAT row is outside your department, so the whole file is refused with that row's error:

```bash
curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $HOD" -X POST localhost:8080/v1/programmes/import -F file=@programmes.csv | jq '[.params.errors[] | {row, column, code}]'
```

As `vdp_sc` (the whole faculty), both rows import as drafts:

```bash
curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $VDP" -X POST localhost:8080/v1/programmes/import -F file=@programmes.csv | jq '{created, codes: [.items[].code]}'
```

Options and contributing departments aren't in the file. Add them afterwards with `PATCH`.

## 10. Audit log

```bash
docker compose exec postgres psql -U postgres -d unisys -c "select action, reason, created_at from audit_log where entity_type = 'programme' order by created_at desc limit 12;"
```

## Reset

```bash
docker compose down -v
```

```bash
make dev
```
