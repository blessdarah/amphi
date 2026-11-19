# Manual test: role assignments (M04)

Give people roles over units, change when they end, revoke them, and see the effect on what they can do. The automated version is `TestRoleAssignments` in `internal/server/roles_integration_test.go`.

## Endpoints

| Method | Path | Who | Result |
|---|---|---|---|
| `GET` | `/v1/roles` | Anyone signed in | The role catalogue |
| `POST` | `/v1/role-assignments` | System administrator | 201 |
| `GET` | `/v1/role-assignments` | Your own: anyone. Everyone's: system admin, registrar, VC | Newest first |
| `GET` | `/v1/role-assignments/{id}` | Same | One assignment |
| `PATCH` | `/v1/role-assignments/{id}` | System administrator | New end date |
| `POST` | `/v1/role-assignments/{id}/revoke` | System administrator | Ended now |
| `GET` | `/v1/people` | System admin, registrar, VC | People with an account, to choose whom to appoint |

A role is **position + scope + dates** (Admin Flows A-02). There is no delete: assignments are kept as history.

| Role | Scope | Critical |
|---|---|---|
| `system_admin`, `vice_chancellor`, `registrar`, `bursar` | institution | yes |
| `dvc_teaching`, `dvc_research`, `dvc_internal_control`, `director_academic_affairs`, `director_student_affairs`, `director_hr`, `internal_auditor`, `cashier` | institution | |
| `dean`, `vice_dean_programmes`, `vice_dean_research`, `vice_dean_student_records`, `faculty_officer`, `faculty_exams_officer` | a faculty or school | |
| `hod`, `department_secretary` | a department | |

Many of these give no permissions yet, because the modules that check them (calendar, marks, HR…) aren't built. Granting them still records who holds which position, from when to when. Roles over a level, course, offering, exam session, office, hall or clinic (coordinators, lecturers, invigilators, wardens…) come once those exist.

Rules:
- **States:** `scheduled` (starts later) → `active` → `expired` (end date passed) or `revoked`.
- **Only the system administrator grants, changes and revokes roles** (A-02). The registrar and the VC can see everyone's assignments but not change them.
- **Nobody grants, changes or revokes their own roles** (403 `role.self`).
- **The scope must be an active unit of the right kind** (422 `role.wrong_scope`): faculty roles over a faculty or school, department roles over a department, institution roles over nothing.
- **Dates:** the start defaults to now and can't be in the past. The end is optional, but **acting roles need one**.
- The same person can't hold the same role over the same unit for **overlapping periods** (409 `role.already_held`).
- **Only current assignments change** (409 `role.ended`). You can change an assignment's end date. To change the person, role or unit, revoke it and assign again.
- **The last current holder of a critical role** (system administrator, VC, registrar, bursar) **can't be revoked** (409 `role.last_holder`): appoint someone else first.
- **Revoking takes effect immediately.** The person loses the permissions on their next request.
- Every change writes one audit row and one outbox event.

## 1. Start the stack and get tokens

The other session added a `sysadmin` login, so recreate Keycloak once if you haven't since:

```bash
make dev
```

```bash
docker compose up -d --force-recreate idp
```

```bash
tok() { curl -s -d grant_type=password -d client_id=unisys-dev -d username=$1 -d password=password \
  http://localhost:8081/realms/uba/protocol/openid-connect/token | jq -r .access_token; }
```

```bash
REG=$(tok registrar); SYS=$(tok sysadmin); VC=$(tok vc); BUR=$(tok bursar); STU=$(tok student01)
```

```bash
api() { local t=$1; shift; curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $t" -H 'Content-Type: application/json' "$@"; }
```

Ids at uba (deterministic):

```bash
BURSAR=5497f114-3e48-5aa3-aae8-502079367e24; SYSADMIN=f34dd366-515f-5388-a07b-0f96379ce422; HIS=d52b761e-f972-5749-9b05-0305deb2bc0d; SC=5e4a5ffc-ab6d-5e93-acd1-70a79dbdc424
```

We'll make the **bursar** (Grace Mbuh) the acting Head of the History department (HIS). That's an odd appointment, but it's a person with a login and no department role, and History owns no courses yet.

## 2. Catalogue, people, current roles

```bash
api $STU localhost:8080/v1/roles | jq '.roles[] | {key, name, scope, critical}'
```

Add `-H 'Accept-Language: fr'` for the French names.

```bash
api $REG "localhost:8080/v1/people?q=Mbuh" | jq '.items'
```

```bash
api $BUR "localhost:8080/v1/role-assignments?userId=$BURSAR" | jq '.items[] | {role, scope, state}'
```

Expect one row: `bursar`, institution, active. Anyone can list their own. Listing everyone's as a student gives 403.

## 3. Before: the bursar can't create a History course

```bash
api $BUR -X POST localhost:8080/v1/courses -d '{"departmentId": "'$HIS'", "code": "HIS101", "titleEn": "World History", "titleFr": "Histoire du monde", "credits": 4, "hours": {"lecture": 30, "tutorial": 15, "practical": 0}, "weighting": {"ca": 40, "exam": 60}}' | jq .code
```

Expect `"access.denied"`.

## 4. Appoint them acting HOD (system administrator)

```bash
END=$(date -u -v+14d +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -d '+14 days' +%Y-%m-%dT%H:%M:%SZ)
```

```bash
api $SYS -X POST localhost:8080/v1/role-assignments -i -d '{"userId": "'$BURSAR'", "role": "hod", "scopeId": "'$HIS'", "acting": true, "validTo": "'$END'", "reason": "Acting while the HOD is on leave"}'
```

Expect `201`, `"state": "active"`, `"roleName": "Head of Department"`, `"acting": true`.

```bash
A=$(api $VC "localhost:8080/v1/role-assignments?role=hod&scopeId=$HIS&state=active" | jq -r '.items[0].id'); echo $A
```

Things that must fail:

| Try | Body change | Expect |
|---|---|---|
| Acting without an end | remove `validTo` | 422, `params.field = validTo` |
| A faculty as the scope | `"scopeId": "'$SC'"` | 422 `role.wrong_scope` |
| Unknown role | `"role": "wizard"` | 422 `role.unknown_role` |
| Same again | repeat the request | 409 `role.already_held` |
| The registrar grants it | `api $REG ...` with the same body | 403 `access.denied` (system admin only) |
| The system admin appoints themselves | `"userId": "'$SYSADMIN'"` | 403 `role.self` |
| Starts yesterday | `"validFrom": "2026-01-01T00:00:00Z"` | 422, `params.field = validFrom` |

## 5. After: the role works straight away

Run the course request from step 3 again. Expect `201`: the bursar is now HOD of History.

## 6. Extend the acting period

```bash
LATER=$(date -u -v+30d +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -d '+30 days' +%Y-%m-%dT%H:%M:%SZ); api $SYS -X PATCH localhost:8080/v1/role-assignments/$A -d '{"version": 1, "validTo": "'$LATER'"}' | jq '{validTo, version}'
```

Then:
- Sending `"validTo": null` for an acting role → 422: acting roles always end.
- Sending `"version": 1` again → 409 `conflict.stale_version`.
- The registrar or the bursar trying to change or revoke it → 403. Only the system administrator has `role.assign`, and nobody changes their own roles anyway.

## 7. Revoke, and the role stops working

```bash
api $SYS -X POST localhost:8080/v1/role-assignments/$A/revoke -d '{"version": 2, "reason": "HOD back from leave"}' | jq '{state, revokedAt, validTo}'
```

Expect `"state": "revoked"`, and `validTo` set to now. A History course request as the bursar is now 403 again. Revoking twice gives 409 `role.ended`. The assignment still shows in the bursar's list with `state=revoked`.

## 8. The last registrar can't be removed

```bash
R=$(api $VC "localhost:8080/v1/role-assignments?role=registrar&state=active" | jq -c '.items[0] | {id, version}'); echo $R
```

```bash
api $SYS -X POST localhost:8080/v1/role-assignments/$(echo $R | jq -r .id)/revoke -d "{\"version\": $(echo $R | jq .version)}" | jq .code
```

Expect `"role.last_holder"`. The system administrator would first appoint a second registrar, then revoke this one.

## 9. Audit log

```bash
docker compose exec postgres psql -U postgres -d unisys -c "select action, reason, created_at from audit_log where entity_type = 'role_assignment' order by created_at desc limit 10;"
```

## Not built yet (from A-02)

- **Permission preview:** what the person will be able to do, shown before saving.
- **Separation-of-duties warnings:** flagged, not blocked.
- **Delegation:** of the Inbox.
- **Ending all of a person's roles when they leave** (A-04).
- **Creating staff accounts.** People must already have an account; `GET /v1/people` lists them.

## Reset

```bash
docker compose down -v
```

```bash
make dev
```

## In the web app (Paper P0-02)

The same assignments, as pages under **Setup → People & access**. The automated version is `TestWebRolesAndAccess` in `internal/server/web_access_integration_test.go`. Sign in at `http://uba.localhost:8080/admin/roles` as `sysadmin` (password `password`).

| Page | Address | What to check |
|---|---|---|
| Roles | `/admin/roles` | All 20 catalogue roles, how many people hold each, the latest change. **All · Held · Nobody yet** filter, and search |
| One role | `/admin/roles/hod` | **Permissions**: the matrix (area × View, Create, Edit, Approve, Publish, Configure) read from `access.Policy`. A cell narrower than the whole university says so in its label, e.g. HOD's Edit on Courses is "Allowed · Department". **People**: current holders, with **End**. **History**: every assignment of the role |
| End a role | **End** on People | A dialog asks for a reason, then ends it at once. Ending your own role → *You can't grant, change or revoke your own roles*. Ending the last system administrator → refused (BR-ACCESS-011) |
| Separation of duties | `/admin/roles/duties` | The seven BR-ACCESS duty rules. 008, 009 and 015 are on now. 001, 002, 003 and 006 come with marks, results, payment approval and teaching loads |
| Change history | `/admin/roles/history` | Every role given or ended, latest first, with who did it and the reason |
| Scopes | `/admin/scopes` | The org tree with who leads each unit (system admin, VC, registrar, deans, HODs), **All roles** for everyone. Vacancies say "Vacant · assign" |
| Assign a role | **Assign a role**, or a vacancy | The drawer: find a person by name, choose a role and where, start (today or later), optional end, acting, reason. A faculty role over the whole university → *Choose a unit of the role's kind* |
| Preview | `/admin/roles/preview` | Pick a person: what their roles let them do per area, where it's narrowed (e.g. "Only in Computer Science"), and why the rest is hidden (module off, no permission) |

Who sees what:
- **System administrator:** everything, and the only one who assigns and ends roles.
- **Registrar and VC:** the same pages, read-only, with no Assign or End.
- **Anyone else:** gets *Roles are for system admins* (403).

Roles and permissions themselves are fixed by the platform for now: the matrix only shows `access.Policy`. Custom roles and editable permissions need a change to the access model (ADR-001) first.
