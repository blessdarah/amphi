# Manual test: curriculum versions (M02, A-07)

A curriculum version lists, for one programme, the courses its students take level by level and
semester by semester. It goes HOD → Vice-Dean programmes → Dean → DVC teaching (senate) and is then
locked. The automated version of these checks is `TestCurriculumChain` and
`TestCurriculumSeededActive` in `internal/server/itest/foundation/curricula_test.go`.

## Endpoints

| Method | Path | Who | Result |
|---|---|---|---|
| `POST` | `/v1/curricula` | HOD (own department) · Vice-Dean programmes (faculty) | 201 draft, blank or `copyFrom` another version |
| `GET` | `/v1/curricula?programmeId=&departmentId=&status=` | Anyone signed in | Newest first; `status=at_dean` is what waits on the Dean |
| `GET` | `/v1/curricula/{id}` | Anyone signed in | Groups, courses and the approval history |
| `PATCH` | `/v1/curricula/{id}` | HOD · Vice-Dean programmes | Intake year or notes, while draft or returned |
| `PUT` | `/v1/curricula/{id}/contents` | HOD · Vice-Dean programmes | Replaces every group and course (the builder's save) |
| `GET` | `/v1/curricula/{id}/checks` | Anyone signed in | Submission checks and the credit counter; nothing saved |
| `GET` | `/v1/curricula/{id}/diff?against=` | Anyone signed in | Added, removed and changed courses; default: the version in force before it |
| `POST` | `/v1/curricula/{id}/submit` | HOD · Vice-Dean programmes | To the Vice-Dean (`at_vice_dean`) |
| `POST` | `/v1/curricula/{id}/approve` | Whoever decides the stage it waits on | Vice-Dean → `at_dean`, Dean → `at_senate`, DVC teaching → `approved` |
| `POST` | `/v1/curricula/{id}/return` | Whoever decides the stage it waits on | `returned`, with a required comment |
| `DELETE` | `/v1/curricula/{id}?version=` | HOD · Vice-Dean programmes | Draft or returned only; 204 |

```
draft ──submit──► at_vice_dean ──approve──► at_dean ──approve──► at_senate ──approve──► approved (locked)
  ▲                    │                       │                     │
  └──── edit ◄── returned ◄─────── return (comment) ─────────────────┘
```

Rules:
- **One version per intake year** per programme (`fromYear`: 2027 = the 2027/28 intake). A second one → 409 `curriculum.year_taken`. Closed and retired programmes get no new version (409 `curriculum.programme_not_open`).
- **Contents** (`PUT …/contents`): levels from 1 to the programme's number of levels, semesters 1 and 2, options are the programme's and only from their level on. Elective courses need a group of the same level, semester and option. Each course appears once per option. Course codes and credits are **copied in** when saved, so a later change in the course bank doesn't alter the version (BR-FND-013). A course that doesn't exist → 422 `curriculum.unknown_course`. Credit totals are not checked on save, so a draft can be incomplete.
- **Checks before submission** (BR-FND-011, `GET …/checks`):

  | `code` | Means |
  |---|---|
  | `semester_empty` | A semester of a level has no credits |
  | `semester_below_min` · `semester_above_max` | Outside the programme's semester credit limits (`limit`) |
  | `total_mismatch` | Credits across all levels ≠ the programme's total (`limit`), per option |
  | `course_not_active` | A retired or deleted course |
  | `group_empty` · `group_unsatisfiable` | An elective group with no courses, or fewer credits than its minimum |

  A semester counts its core courses plus each elective group's minimum. Before an option is chosen everyone follows the common path; from the option's level, each option is counted separately. Submitting with problems → 422 `curriculum.checks_failed` with `params.problems`.
- **Separation of duties** (BR-ACCESS-018, draft): whoever submitted a version can't decide on it at any stage (403 `curriculum.own_submission`), and nobody decides two stages of the same submission (403 `curriculum.already_decided`). A return starts a new round.
- **Approved is locked** (BR-FND-008): edits → 409 `curriculum.locked`, delete → 409 `curriculum.not_deletable`. A change means a new version (start one with `copyFrom`).
- **Phase** of an approved version, worked out from intake years: `active` (the newest one already in force for this year's intake), `approved` (for a later intake) or `superseded`.
- **Courses in an approved version are in use** (BR-FND-015): they can't be deleted, and their credits and weighting can't change (`course.in_use`, `course.change_needs_approval`).
- **While the institution is being set up**, submitting records the version as approved at once (its curricula were approved before the system existed, as with faculties and programmes, BR-FND-016).
- Every change writes one `audit_log` row and one outbox event (`foundation.Curriculum*.v1`). Every decision is kept in `decisions`, with its comment and reference (faculty board minute, senate resolution).
- Not built: a configurable number of stages (BR-FND-010; fixed at three), prerequisite order (no prerequisites yet), and the Inbox (A-22): use `GET /v1/curricula?status=…` for now.

## 1. Start the stack and get tokens

There is a new login, `dvc_teaching`, at uba, so recreate Keycloak once to import it:

```bash
make dev
```

```bash
docker compose up -d --force-recreate idp
```

`make dev` migrates (adds `00019_curriculum_versions.sql`) and seeds. In another terminal:

```bash
tok() { curl -s -d grant_type=password -d client_id=unisys-dev -d username=$1 -d password=password \
  http://localhost:8081/realms/uba/protocol/openid-connect/token | jq -r .access_token; }
```

```bash
HOD=$(tok hod_csc); VDP=$(tok vdp_sc); DEAN=$(tok dean_sc); DVC=$(tok dvc_teaching); STU=$(tok student01)
```

```bash
api() { local t=$1; shift; curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $t" -H 'Content-Type: application/json' "$@"; }
```

Seeded at uba: **BSC-CSC v1 (2024)**, approved during set-up, the version the seeded students follow (`phase: active`). It holds four courses and isn't complete (it doesn't reach 180 credits).

```bash
BSC=$(api $STU localhost:8080/v1/programmes?q=BSC-CSC | jq -r '.items[0].id'); V1=$(api $STU "localhost:8080/v1/curricula?programmeId=$BSC" | jq -r '.items[0].id')
```

```bash
api $STU localhost:8080/v1/curricula/$V1 | jq '{label, status, phase, entries: [.entries[] | {courseCode, level, semester}]}'
```

## 2. Start v2 from v1 and see why it can't be submitted yet

```bash
V2=$(api $HOD -X POST localhost:8080/v1/curricula -d "{\"programmeId\":\"$BSC\",\"fromYear\":2027,\"copyFrom\":\"$V1\"}" | jq -r .id)
```

```bash
api $HOD localhost:8080/v1/curricula/$V2/checks | jq '{ok, problems: [.problems[] | {code, level, semester, credits, limit}], totals}'
```

Expect `ok: false`: several `semester_empty`, and `total_mismatch` with `credits: 23`, `limit: 180`.

```bash
api $HOD -X POST localhost:8080/v1/curricula/$V2/submit -d '{"version":1}' | jq '{code, problems: (.params.problems | length)}'
```

Expect `curriculum.checks_failed`. The diff against v1 is empty (a straight copy):

```bash
api $STU localhost:8080/v1/curricula/$V2/diff | jq '{baseLabel, added: (.added|length), removed: (.removed|length), changed: (.changed|length)}'
```

## 3. A small programme, all the way through the chain

A 1-level certificate of 12 credits, max 6 per semester, and two 6-credit courses (fresh codes each run):

```bash
P=CERT-$RANDOM; C=X$(printf '%02d' $((RANDOM % 100)))
```

```bash
CSC=$(api $STU "localhost:8080/v1/departments?q=CSC" | jq -r '.items[0].id')
```

```bash
PID=$(api $HOD -X POST localhost:8080/v1/programmes -d "{\"departmentId\":\"$CSC\",\"code\":\"$P\",\"nameEn\":\"Certificate\",\"nameFr\":\"Certificat\",\"cycle\":\"licence\",\"qualificationEn\":\"Certificate\",\"qualificationFr\":\"Certificat\",\"levels\":1,\"totalCredits\":12,\"maxSemesterCredits\":6}" | jq -r .id)
```

```bash
mk() { api $HOD -X POST localhost:8080/v1/courses -d "{\"departmentId\":\"$CSC\",\"code\":\"CS${C}$1\",\"titleEn\":\"Course $1\",\"titleFr\":\"Cours $1\",\"credits\":6,\"hours\":{\"lecture\":30,\"tutorial\":15,\"practical\":0},\"weighting\":{\"ca\":30,\"exam\":70}}" | jq -r .id; }
```

```bash
K1=$(mk 1); K2=$(mk 2)
```

```bash
ID=$(api $HOD -X POST localhost:8080/v1/curricula -d "{\"programmeId\":\"$PID\",\"fromYear\":2027}" | jq -r .id)
```

```bash
api $HOD -X PUT localhost:8080/v1/curricula/$ID/contents -d "{\"version\":1,\"groups\":[],\"entries\":[{\"courseId\":\"$K1\",\"level\":1,\"semester\":1,\"kind\":\"core\"},{\"courseId\":\"$K2\",\"level\":1,\"semester\":2,\"kind\":\"core\"}]}" | jq '{version, entries: (.entries|length)}'
```

```bash
api $HOD localhost:8080/v1/curricula/$ID/checks | jq '{ok, semesters}'
```

Expect `ok: true`, 6 credits in each semester. Submit, then try to decide as the wrong people:

```bash
api $HOD -X POST localhost:8080/v1/curricula/$ID/submit -d '{"version":2}' | jq '{status, waitingOn, version}'
```

```bash
api $DEAN -X POST localhost:8080/v1/curricula/$ID/approve -d '{"version":3}' | jq .code
```

Expect `access.denied`: it waits on the Vice-Dean. The Vice-Dean forwards, the Dean returns it with a comment:

```bash
api $VDP -X POST localhost:8080/v1/curricula/$ID/approve -d '{"version":3,"comment":"Fine"}' | jq '{status, waitingOn}'
```

```bash
api $DEAN -X POST localhost:8080/v1/curricula/$ID/return -d '{"version":4,"comment":"Swap the semesters"}' | jq '{status}'
```

The HOD fixes and resubmits, and it goes all the way:

```bash
api $HOD -X PUT localhost:8080/v1/curricula/$ID/contents -d "{\"version\":5,\"groups\":[],\"entries\":[{\"courseId\":\"$K2\",\"level\":1,\"semester\":1,\"kind\":\"core\"},{\"courseId\":\"$K1\",\"level\":1,\"semester\":2,\"kind\":\"core\"}]}" | jq .version
```

```bash
api $HOD -X POST localhost:8080/v1/curricula/$ID/submit -d '{"version":6}' | jq .status
```

```bash
api $VDP -X POST localhost:8080/v1/curricula/$ID/approve -d '{"version":7}' | jq .status
```

```bash
api $DEAN -X POST localhost:8080/v1/curricula/$ID/approve -d '{"version":8,"reference":"Faculty board 2026/14"}' | jq .status
```

```bash
api $DVC -X POST localhost:8080/v1/curricula/$ID/approve -d '{"version":9,"reference":"Senate resolution 2026/31"}' | jq '{status, phase, decisions: [.decisions[] | {stage, outcome, reference}]}'
```

Expect `approved`, `phase: approved` (the 2027 intake hasn't started), and seven decisions.

## 4. Locked, and its courses are in use

```bash
api $HOD -X PATCH localhost:8080/v1/curricula/$ID -d '{"version":10,"notes":"x"}' | jq .code
```

```bash
api $HOD -X DELETE "localhost:8080/v1/courses/$K1?version=1" | jq .code
```

Expect `curriculum.locked` and `course.in_use`.

## 5. Separation of duties

The Vice-Dean submits a version and then tries to forward it:

```bash
V3=$(api $VDP -X POST localhost:8080/v1/curricula -d "{\"programmeId\":\"$PID\",\"fromYear\":2028,\"copyFrom\":\"$ID\"}" | jq -r .id)
```

```bash
api $VDP -X POST localhost:8080/v1/curricula/$V3/submit -d '{"version":1}' | jq .status
```

```bash
api $VDP -X POST localhost:8080/v1/curricula/$V3/approve -d '{"version":2}' | jq .code
```

Expect `curriculum.own_submission`. What waits on the Vice-Dean:

```bash
api $VDP "localhost:8080/v1/curricula?status=at_vice_dean" | jq '[.items[] | {label, programmeId, submittedBy}]'
```
