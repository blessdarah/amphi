# Manual test: set up a school, then take it live

Load a new school's structure and course bank from spreadsheets, check it's ready, and take it live. It uses the seeded onboarding school **New University** (`newu`), which starts empty with three logins: `registrar`, `sysadmin` and `daa` (Director of Academic Affairs, who publishes the calendar).

In the web app, the system administrator first runs the set-up wizard (name, identity, campuses, conventions, modules): see `setup-wizard.md`. The automated versions are `TestImportFacultiesAndDepartments`, `TestImportAtOnboardingSchool`, `TestImportCourses` and `TestImportTemplates` in `internal/server/itest/foundation/imports_test.go`, and `TestInstitutionGoLive` in `internal/server/itest/foundation/golive_test.go`.

## Endpoints

| Method | Path | Who | Result |
|---|---|---|---|
| `GET` | `/v1/{faculties,departments,courses}/import/template` | Anyone signed in | CSV with the columns and one example row |
| `POST` | `/v1/faculties/import` | Registrar | Faculties and schools from a file |
| `POST` | `/v1/departments/import` | Registrar | Departments from a file |
| `POST` | `/v1/courses/import` | Registrar (any department), HOD (own department) | Courses from a file |
| `GET` | `/v1/institution` | Anyone signed in | The school, its status and, while onboarding, its go-live checks |
| `POST` | `/v1/institution/go-live` | Registrar | Status `onboarding` → `active` |

### How imports behave
- **Upload:** a multipart form with the file in the `file` field. CSV (comma or semicolon, UTF-8, Excel's BOM is fine) or XLSX (first sheet). The format is detected from the content, not the file name. Old `.xls` files are refused: save as `.xlsx` or CSV.
- **Headers:** case, spaces and hyphens don't matter (`Name EN` = `name_en`). Extra columns are ignored. Empty rows are skipped. Row numbers in errors are spreadsheet row numbers (the header is row 1).
- **All or nothing:** every row is checked with the same rules as the single-item endpoints, plus duplicates within the file and codes already taken. If any row fails, **nothing is saved** and you get every error at once (`422 import.invalid_rows`), so you can fix the file and upload it again.
- **Dry run:** `?dryRun=true` checks the file and returns the same report without saving anything.
- **Limits:** 2 MB and 2,000 data rows per file.
- **Faculties** follow the onboarding rule: active while the school is onboarding, proposals for the VC once it's live.
- **Departments** must reference a faculty that already exists and is active: import faculties first.
- **Courses:** an HOD can only import their own department's courses. Other departments' rows come back as row errors (`access.denied`); a file with no row they may import is refused with 403.
- Each created item gets its own audit row (reason `import: <file name>`) and outbox event.

| Resource | Required columns | Optional columns |
|---|---|---|
| Faculties | `code`, `name_en`, `name_fr` | `type` (`faculty` or `school`, default `faculty`) |
| Departments | `faculty_code`, `code`, `name_en`, `name_fr` | |
| Courses | `department_code`, `code`, `title_en`, `title_fr`, `credits`, `lecture_hours`, `tutorial_hours`, `practical_hours`, `ca_weight`, `exam_weight` | `language` (`en`, `fr`, `bilingual`, default `en`), `description` |

For courses, the hour columns must be present but an empty cell counts as 0.

Successful report (200 for a dry run, 201 when saved):

```json
{ "dryRun": false, "rowsRead": 2, "created": 2,
  "items": [{ "row": 2, "id": "…", "code": "SCI" }, { "row": 3, "id": "…", "code": "ART" }],
  "errors": [] }
```

Failed file (422): a problem with `"code": "import.invalid_rows"` and `params: {rowsRead, errors: [{row, column, code, message, params}]}`. Messages are in the caller's language.

### How go-live behaves
- Only from `onboarding`. Any other status → 409 `institution.not_onboarding`. It's one-way: there's no endpoint back.
- **Checks** (all must pass): `active_faculty` (at least one active faculty or school), `active_department` (at least one active department) and `academic_year_published` (a published academic calendar, see [calendar.md](calendar.md)). If one fails → 409 `institution.not_ready` with `params.failed`, e.g. `["active_department"]`. More checks will be added (grading scale, fee structures).
- On success: status `active`, one audit row (`institution.go_live`, with your optional reason) and one outbox event (`foundation.InstitutionWentLive.v1`).
- **From then on, new faculties are proposals for the VC.**
- The api caches each school's status. The instance that handled the go-live applies it at once; other instances catch up within 60 seconds.

## 1. Start the stack and get a token

```bash
make dev
```

If you haven't since the faculties guide, recreate Keycloak once so it imports the `newu` realm:

```bash
docker compose up -d --force-recreate idp
```

```bash
NREG=$(curl -s -d grant_type=password -d client_id=unisys-dev -d username=registrar -d password=password http://localhost:8081/realms/newu/protocol/openid-connect/token | jq -r .access_token)
```

```bash
napi() { curl -s -H 'Host: newu.localhost' -H "Authorization: Bearer $NREG" "$@"; }
```

> If you already ran the faculties guide's onboarding section, New University has a `SCI` faculty and a `PHY` department. Use other codes below, or reset (see the end).

## 2. Look at the school before setup

```bash
napi localhost:8080/v1/institution | jq '{name, status, ready, checks}'
```

Expect `"status": "onboarding"`, `"ready": false`, and all three checks `false`. Going live now fails:

```bash
napi -X POST localhost:8080/v1/institution/go-live | jq '{code, params}'
```

Expect `"institution.not_ready"` with `"failed": ["active_faculty", "active_department", "academic_year_published"]`.

> Campuses and modules are part of set-up too, but not go-live checks. New University starts with every module licensed and none switched on, so its non-core endpoints answer 403 `module.disabled` until its system administrator switches them on. See [campuses-and-modules.md](campuses-and-modules.md).

## 3. Get the templates

```bash
napi localhost:8080/v1/faculties/import/template
```

The same works for `departments` and `courses`. Save one with `-o faculties.csv` and open it in Excel or LibreOffice: the first row is the column names, the second an example.

## 4. Import faculties

Make a file (or fill the template in a spreadsheet and export it as CSV or XLSX):

```bash
printf 'code,name_en,name_fr,type\nSCI,Faculty of Science,Faculté des Sciences,faculty\nART,Faculty of Arts,Faculté des Arts,faculty\nENG,School of Engineering,École d’ingénieurs,school\n' > faculties.csv
```

Check it first:

```bash
napi -X POST "localhost:8080/v1/faculties/import?dryRun=true" -F file=@faculties.csv | jq '{dryRun, rowsRead, created}'
```

Expect `"dryRun": true`, `"rowsRead": 3`, `"created": 0`. Nothing is saved. Now import it:

```bash
napi -X POST localhost:8080/v1/faculties/import -F file=@faculties.csv | jq '{created, items}'
```

Expect `201` with `"created": 3`. They're **active**, because the school is onboarding:

```bash
napi localhost:8080/v1/faculties | jq '.items[] | {code, type, status}'
```

## 5. Import departments, and see row errors

A file with mistakes:

```bash
printf 'faculty_code,code,name_en,name_fr\nSCI,PHY,Physics,Physique\nSCI,CHM,Chemistry,\nXYZ,BIO,Biology,Biologie\nART,PHY,Philosophy,Philosophie\n' > departments.csv
```

```bash
napi -X POST localhost:8080/v1/departments/import -F file=@departments.csv | jq '{code, rows: .params.rowsRead, errors: [.params.errors[] | {row, column, code, message}]}'
```

Expect `422 import.invalid_rows`, nothing saved, and errors for each bad row:
- row 3, `name_fr`: required;
- row 4, `faculty_code`: `orgunit.unknown_faculty` (there's no `XYZ`);
- row 5, `code`: `import.duplicate_code` (`PHY` is already on row 2).

Fix the file and import it again:

```bash
printf 'faculty_code,code,name_en,name_fr\nSCI,PHY,Physics,Physique\nSCI,CHM,Chemistry,Chimie\nART,PHL,Philosophy,Philosophie\nENG,CIV,Civil Engineering,Génie civil\n' > departments.csv
```

```bash
napi -X POST localhost:8080/v1/departments/import -F file=@departments.csv | jq '{created, codes: [.items[].code]}'
```

Expect `"created": 4`.

## 6. Import courses (semicolon CSV, as French Excel saves it)

```bash
printf 'department_code;code;title_en;title_fr;credits;lecture_hours;tutorial_hours;practical_hours;ca_weight;exam_weight;language\nPHY;PHY101;Mechanics;Mécanique;6;30;15;15;30;70;en\nCHM;CHM101;General Chemistry;Chimie générale;6;30;15;15;40;60;fr\nPHL;PHL101;Logic;Logique;4;30;15;;30;70;bilingual\n' > courses.csv
```

```bash
napi -X POST localhost:8080/v1/courses/import -F file=@courses.csv | jq '{created, codes: [.items[].code]}'
```

Expect `"created": 3`. The empty practical-hours cell for `PHL101` counts as 0. To see validation, change a weighting to `50;70`: that row comes back with `column: ca_weight` and `import.invalid_value`.

An XLSX works the same way: open `courses.csv` in a spreadsheet, save as `.xlsx`, and upload that file instead (with new codes, since these are taken now).

## 7. Publish the first calendar

The structure is in, but `ready` is still `false`: `academic_year_published` fails. The Director of Academic Affairs publishes a year with at least one semester (the full calendar guide is [calendar.md](calendar.md)):

```bash
NDAA=$(curl -s -d grant_type=password -d client_id=unisys-dev -d username=daa -d password=password http://localhost:8081/realms/newu/protocol/openid-connect/token | jq -r .access_token)
```

```bash
ndaa() { curl -s -H 'Host: newu.localhost' -H "Authorization: Bearer $NDAA" -H 'Content-Type: application/json' "$@"; }
```

```bash
Y=$(ndaa -X POST localhost:8080/v1/academic-years -d '{"code":"2026/27","startsOn":"2026-09-01","endsOn":"2027-07-31"}' | jq -r .id); echo $Y
```

```bash
ndaa -X POST localhost:8080/v1/academic-years/$Y/semesters -d '{"version":1,"number":1,"nameEn":"First semester","nameFr":"Premier semestre","startsOn":"2026-09-01","endsOn":"2027-01-31"}' | jq '{version, semesters: [.semesters[].name]}'
```

```bash
ndaa -X POST localhost:8080/v1/academic-years/$Y/publish -d '{"version":2}' | jq '{status, version}'
```

Expect `"status": "published"`.

## 8. Take the school live

```bash
napi localhost:8080/v1/institution | jq '{status, ready, checks}'
```

Expect `"ready": true` and all three checks `true`.

```bash
napi -X POST localhost:8080/v1/institution/go-live -H 'Content-Type: application/json' -d '{"reason": "Structure and course bank loaded"}' | jq '{status, ready, checks}'
```

Expect `"status": "active"` and `"checks": []`. Then:
- Going live again → 409 `institution.not_onboarding`.
- A new faculty is now a **proposal**:

```bash
printf 'code,name_en,name_fr\nMED,Faculty of Medicine,Faculté de Médecine\n' > more.csv; napi -X POST localhost:8080/v1/faculties/import -F file=@more.csv | jq '.items'; napi "localhost:8080/v1/faculties?q=MED" | jq '.items[] | {code, status}'
```

Expect `"status": "proposed"`.

## 9. HOD scope (uba, optional)

At uba, `hod_csc` may only import CSC courses:

```bash
HOD=$(curl -s -d grant_type=password -d client_id=unisys-dev -d username=hod_csc -d password=password http://localhost:8081/realms/uba/protocol/openid-connect/token | jq -r .access_token)
```

```bash
printf 'department_code,code,title_en,title_fr,credits,lecture_hours,tutorial_hours,practical_hours,ca_weight,exam_weight\nCSC,CSC401,Compilers,Compilation,6,30,15,15,30,70\nMAT,MAT401,Topology,Topologie,6,30,15,15,30,70\n' > hod.csv; curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $HOD" -X POST "localhost:8080/v1/courses/import?dryRun=true" -F file=@hod.csv | jq '[.params.errors[]? | {row, column, code}]'
```

Expect one error: row 3, `department_code`, `access.denied`. A file with only MAT rows is refused with 403.

## 10. Audit log

```bash
docker compose exec postgres psql -U postgres -d unisys -c "select action, entity_type, reason, created_at from audit_log where tenant_id = (select id from tenants where slug = 'newu') order by created_at desc limit 15;"
```

Expect `orgunit.create` and `course.create` rows with reason `import: <file>`, and one `institution.go_live` row with your reason.

## Reset

Going live is one-way, so to try again from an empty onboarding school, reset the local database:

```bash
docker compose down -v
```

```bash
make dev
```
