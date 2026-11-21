# Manual test: the structure tree, unit details and head appointments (A-03)

What the faculties and departments pages (Paper P0-03) need from the API, as the seeded users, against your local stack.
The automated versions are `TestStructureWhileOnboarding` and `TestHeadAppointmentsOnceLive` in `internal/server/structure_integration_test.go`. Faculties and departments themselves are in [faculties.md](faculties.md) and [departments.md](departments.md).

## What's new

| Method | Path | Who | Result |
|---|---|---|---|
| `GET` | `/v1/structure` | Anyone signed in | Every faculty and school with its departments: head, appointment waiting, open programmes, active courses, current students, vacant posts (US-M01-10) |
| `POST` / `PATCH` | `/v1/faculties`, `/v1/departments` | Registrar | Also take `established` (a date, not in the future) and `colour` (`blue`, `sun`, `peach`, `sage`, `lilac`, `teal`, `rose`, `stone`). On `PATCH`, an empty value clears it |
| `POST` | `/v1/departments/{id}/move` | Registrar | Puts the department under another faculty, **only while the school is onboarding** |
| `POST` | `/v1/head-appointments` | Registrar | Proposes a Dean (`role: dean`, over a faculty or school) or a head of department (`role: hod`) |
| `GET` | `/v1/head-appointments` | Registrar, VC, whoever reads roles; `?toDecide=true` for a Dean | Newest first; `toDecide` keeps the pending ones you can decide |
| `POST` | `/v1/head-appointments/{id}/confirm` | The faculty's Dean (head of department) or the VC (both) | Grants the role from the start of the term |
| `POST` | `/v1/head-appointments/{id}/decline` | Same | Needs a `reason` |
| `POST` | `/v1/head-appointments/{id}/withdraw` | Registrar | Before anyone decides |

Rules:
- **While the school is onboarding, the system administrator does the admin work too** (decision, 19 Nov 2026): creating, editing, archiving, importing and moving units, and appointing heads directly (`POST /v1/role-assignments`, A-02). Once live, only the registrar edits the structure.
- **Moving a department** is for correcting the set-up: it is refused once the school is live (409 `orgunit.move_live`; the dated, approved move of BR-FND-003 isn't built), when students are on its programmes (409 `orgunit.has_students`: their faculty is on their record), and to the faculty it's already in (422 `orgunit.same_faculty`). Roles over the old faculty stop covering it at once.
- **A faculty with current students can't be archived** (409 `orgunit.in_use`, `params.currentStudents`), as well as one with active departments.
- **Head appointments** (once live): the registrar proposes; the Dean of the faculty confirms a head of department (the VC when there's no Dean, or as well); the VC confirms a Dean. Whoever proposed it can't decide it (403 `role.own_appointment`), nor can the person appointed (403 `role.self`). Nobody may hold the post for part of the term (409 `role.post_taken`: end their term first), and one appointment waits per post (409 `role.appointment_waiting`). A term that should have started while it waited starts when it's confirmed.
- The structure shows a unit's **head** (holding the post today) and its **pending** appointment. `vacant` counts active units with nobody in post; proposals and archived units have no post to fill.

## 1. Start the stack and get tokens

```bash
make dev
```

`make dev` migrates (adds `00018_org_structure.sql`). In another terminal:

```bash
tok() { curl -s -d grant_type=password -d client_id=unisys-dev -d username=$1 -d password=password \
  http://localhost:8081/realms/uba/protocol/openid-connect/token | jq -r .access_token; }
```

```bash
REG=$(tok registrar); VC=$(tok vc); DEAN=$(tok dean_sc); STU=$(tok student01)
```

```bash
api() { local t=$1; shift; curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $t" -H 'Content-Type: application/json' "$@"; }
```

```bash
SC=5e4a5ffc-ab6d-5e93-acd1-70a79dbdc424
```

## 2. The tree (anyone signed in)

```bash
api $STU localhost:8080/v1/structure | jq '{vacant, faculties: [.faculties[] | {code, status, head: .head.name, vacant, students, programmes, departments: [.departments[]? | {code, head: .head.name}]}]}'
```

Expect `SC` with its Dean (Ernest Tita) and `CSC` and `MAT` with their heads, `FA` with `HIS`, and `MED` as `proposed`. Add `?archived=true` for archived units.

## 3. Founding date and colour

```bash
V=$(api $REG localhost:8080/v1/faculties/$SC | jq .version); api $REG -X PATCH localhost:8080/v1/faculties/$SC -d '{"version": '$V', "established": "1993-10-01", "colour": "blue"}' | jq '{established, colour, version}'
```

A date in the future is refused (422 `request.invalid`, `params.field: established`). `"colour": ""` clears the colour.

## 4. Propose a head of department; the Dean confirms

A new department under Science, with nobody in post:

```bash
GEO=$(api $REG -X POST localhost:8080/v1/departments -d '{"facultyId": "'$SC'", "code": "GEO'$RANDOM'", "nameEn": "Geology", "nameFr": "Géologie", "colour": "sage"}' | jq -r .id); echo $GEO
```

The Vice-Dean for programmes (Pauline Asong) is proposed as its head:

```bash
ASONG=$(api $REG "localhost:8080/v1/people?q=Asong" | jq -r '.items[0].userId'); APP=$(api $REG -X POST localhost:8080/v1/head-appointments -d '{"unitId": "'$GEO'", "role": "hod", "userId": "'$ASONG'", "reason": "Senate 2026/41"}' | jq -r .id); echo $APP
```

The tree now shows it as `pending` for that department. The registrar can't confirm their own proposal:

```bash
api $REG -X POST localhost:8080/v1/head-appointments/$APP/confirm -d '{"version": 1}' | jq '{status, code}'
```

Expect 403. The Dean of Science sees it waiting for them, and confirms:

```bash
api $DEAN "localhost:8080/v1/head-appointments?toDecide=true" | jq '[.items[] | {role, name, status}]'
```

```bash
api $DEAN -X POST localhost:8080/v1/head-appointments/$APP/confirm -d '{"version": 1}' | jq '{status, assignmentId}'
```

Expect `confirmed` and an `assignmentId`: Pauline Asong is now head of Geology (`GET /v1/role-assignments?role=hod` as the registrar). Proposing someone else for the same post now gives 409 `role.post_taken`.

Declining instead needs a reason (`{"version": 1, "reason": "..."}`), and the registrar can withdraw a proposal nobody has decided yet (`/withdraw`).

## 5. While a school is onboarding

At **newu** (onboarding), sign in as its system administrator and create a faculty and department with `POST /v1/faculties` and `POST /v1/departments`, as in [faculties.md](faculties.md) §2. Then move the department to another faculty:

```bash
api $NSA -X POST localhost:8080/v1/departments/$DEPT/move -d '{"version": 1, "facultyId": "'$OTHER'"}' | jq '{facultyId, version}'
```

At uba (live) the same call gives 409 `orgunit.move_live`.

## In the web app (Paper P0-03)

The automated versions are `TestWebStructureWhileOnboarding` and `TestWebStructureOnceLive` in `internal/server/web_structure_integration_test.go`. Sign in at `http://uba.localhost:8080/admin/structure` (or **Academics** in the rail). Every password is `password`.

| Sign in as | What to try |
|---|---|
| `registrar` | **New faculty**: it becomes a proposal (the school is live). On its page: "Waiting for the Vice-Chancellor", no Approve button for you. On an active faculty: **Add department**, pick a head in the drawer (search, then pick): the drawer says the Dean confirms; the department shows "Awaiting Dean". Click it: the dialog has **Withdraw** |
| `vc` | The proposed faculty: **Approve** or **Refuse** (with a reason). A Dean appointment waiting: **Confirm** or **Decline** |
| `dean_sc` | Faculty of Science: a head of department waiting shows **Confirm** and **Decline** |
| `sysadmin` | At **newu** (onboarding): the empty state, **Import from spreadsheet** (check, then import), **Add first faculty** with a Dean appointed at once, **Move to another faculty** in a department's menu |
| `bursar`, `student01` | Browse the lists and the org chart; no buttons that change anything |

Things to check on the way:
- The **Faculties** view: the banner names the faculties without a Dean or heads, and **Show only these** filters them. **Departments** lists every department with its faculty. **Org chart** outlines vacant posts; **Show vacant only**.
- A faculty's page: **Faculty at a glance** → Show; the Departments tab; the other tabs are greyed out (not built).
- **Archive** a faculty with departments: the dialog lists what blocks it. An empty one asks for its code typed out.
- **Import**: a file with two rows of the same code shows both cells and "This code appears earlier in the file"; nothing is saved until **Import N rows**. The template links download the exact columns.
- A drawer with an error (a code that's taken) stays open with what you typed; reloading the page keeps it open.

## Not built yet (from A-03)

- **Moving a department once live** (BR-FND-003, US-M01-07): from an academic year, approved by the VC, with the scope closure kept per year.
- **Archiving a faculty with a teach-out** (the Archive dialog's "archive after the last cohort graduates") and the VC approving an archive.
- **Staff counts per unit**: staff records have no home department yet (A-04).
- **Affiliated institutes** (US-M01-09).
- **Head appointments in the Inbox** and reminders: the confirmer finds them with `?toDecide=true` until the Inbox (A-22) and notifications (M28) exist.
