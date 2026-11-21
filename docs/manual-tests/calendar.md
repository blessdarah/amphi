# Manual test: academic calendar (M01 C)

Build a year's calendar, publish it, see what is open today, and extend a window that has opened. The automated versions are `TestAcademicCalendar` and `TestAcademicCalendarCopyAndOverrides` in `internal/server/itest/foundation/calendar_test.go`. Domain rules are covered by `internal/foundation/calendar/year_test.go`.

## Endpoints

| Method | Path | Who | Result |
|---|---|---|---|
| `POST` | `/v1/academic-years` | Director of Academic Affairs | 201, a draft, blank or copied (`copyFromYearId`) |
| `GET` | `/v1/academic-years?status=` | Anyone signed in (drafts: DAA only) | Newest first, without semesters or windows |
| `GET` | `/v1/academic-years/{id}` | Same | The whole calendar, each window with today's `state` |
| `PATCH` | `/v1/academic-years/{id}` | DAA | Draft only: code or dates |
| `DELETE` | `/v1/academic-years/{id}?version=` | DAA | Draft only, 204 |
| `POST` | `/v1/academic-years/{id}/publish` | DAA | Draft → published |
| `POST` | `/v1/academic-years/{id}/close` | DAA | Published → closed, after its last day |
| `POST` | `/v1/academic-years/{id}/semesters` | DAA | Draft only |
| `PUT`, `DELETE` | `/v1/academic-years/{id}/semesters/{sid}` | DAA | Draft only; deleting takes its windows too |
| `POST` | `/v1/academic-years/{id}/windows` | DAA; with `facultyId`, also that faculty's Dean | Draft or published |
| `PATCH` | `/v1/academic-years/{id}/windows/{wid}` | Same | Move or extend |
| `DELETE` | `/v1/academic-years/{id}/windows/{wid}?version=` | Same | Only before it opens |
| `POST`, `DELETE` | `/v1/academic-years/{id}/closures[/{cid}]` | DAA | Public holidays and closures |
| `GET` | `/v1/calendar/open-windows?type=&facultyId=` | Anyone signed in | What is open today |

Every change returns the whole year. **One `version` covers the whole calendar**: send the year's current `version` with every change, and use the `version` from the response for the next one. A stale one → 409 `conflict.stale_version`.

Rules:
- **Code** is `YYYY/YY` with the second year following the first (`2026/27`); unique per school. A year lasts at most 18 months.
- **States:** `draft` (only the DAA sees it) → `published` (everyone sees it, other modules use it, go-live needs one) → `closed` (read-only, only after its end date).
- **Semesters** (BR-FND-004): numbered 1–6, inside the year, never overlapping or sharing a number (`calendar.overlap`). Added, changed and removed only while the year is a draft.
- **Windows** (BR-FND-005): 10 types (`course_registration`, `add_drop`, `lectures`, `ca_entry`, `exam_period`, `marks_deadline`, `deliberations`, `results_publication`, `resit_period`, `hall_application`), each inside its semester (`calendar.outside`). One institution window per type and semester, plus at most one **Dean override** per faculty (`calendar.window_exists`). An override replaces the institution's window for that faculty.
- **State of a window**, computed from today's date in the school's time zone: `scheduled` → `open` → `extended` (open past its original end) → `closed`.
- **Once a window has opened in a published year** (BR-FND-006): its start can't move and it can't be removed (`calendar.window_opened`), a change needs a `reason` (`calendar.reason_required`), and the end can't be before today. The first extension keeps the old end in `originalEndsOn`. The change is audited with its reason and sends `foundation.CalendarWindowChanged.v1`, for the notification to the people affected.
- **Copying** a year shifts every date by the gap between the two start dates. Check public holidays afterwards, because they don't move by a fixed gap.
- Dates are `YYYY-MM-DD`, and both ends are included.

## 1. Start the stack and get tokens

```bash
make dev
```

The seed and the Keycloak realms gained a `daa` login at `uba` and `newu`, so recreate Keycloak once to import them:

```bash
docker compose up -d --force-recreate idp
```

```bash
tok() { curl -s -d grant_type=password -d client_id=unisys-dev -d username=$1 -d password=password http://localhost:8081/realms/uba/protocol/openid-connect/token | jq -r .access_token; }
```

```bash
DAA=$(tok daa); DEAN=$(tok dean_sc); REG=$(tok registrar); STU=$(tok student01)
```

```bash
api() { T=$1; shift; curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $T" -H 'Content-Type: application/json' "$@"; }
```

## 2. What is open today

The seed publishes 2026/27 at `uba`. On 17 November 2026, registration and add/drop are over, lectures and CA entry are open, and the exams and semester 2 are still to come.

```bash
api $STU localhost:8080/v1/calendar/open-windows | jq '{today, open: [.open[] | {type, endsOn}]}'
```

Expect `lectures` (ends 2026-12-18) and `ca_entry` (ends 2026-11-30). The Faculty of Science has a Dean override that gives CA entry a week more:

```bash
SC=$(api $STU "localhost:8080/v1/faculties?q=SC&limit=100" | jq -r '.items[] | select(.code=="SC") | .id'); api $STU "localhost:8080/v1/calendar/open-windows?facultyId=$SC" | jq '[.open[] | {type, endsOn, facultyId}]'
```

Expect `ca_entry` ending 2026-12-07, with the faculty's id.

## 3. The whole calendar

```bash
Y=$(api $STU localhost:8080/v1/academic-years | jq -r '.items[0].id'); api $STU localhost:8080/v1/academic-years/$Y | jq '{code, status, version, semesters: [.semesters[] | .name+" "+.startsOn+"→"+.endsOn], windows: [.windows[] | .type+" "+.state], closures: [.closures[].name]}'
```

Expect 2 semesters, 10 windows with their states, and 3 closures. Add `-H 'Accept-Language: fr'` to get `name` in French.

## 4. Extend an open window

```bash
V=$(api $DAA localhost:8080/v1/academic-years/$Y | jq .version); W=$(api $DAA localhost:8080/v1/academic-years/$Y | jq -r '.windows[] | select(.type=="ca_entry" and .facultyId==null) | .id'); echo $V $W
```

```bash
api $REG -X PATCH localhost:8080/v1/academic-years/$Y/windows/$W -d "{\"version\":$V,\"endsOn\":\"2026-12-04\",\"reason\":\"x\"}" | jq '{status, code}'
```

Expect 403: the registrar doesn't manage the calendar.

```bash
api $DAA -X PATCH localhost:8080/v1/academic-years/$Y/windows/$W -d "{\"version\":$V,\"endsOn\":\"2026-12-04\"}" | jq '{status, code}'
```

Expect 409 `calendar.reason_required`. Moving the start instead (`"startsOn":"2026-11-09"`) gives `calendar.window_opened`.

```bash
api $DAA -X PATCH localhost:8080/v1/academic-years/$Y/windows/$W -d "{\"version\":$V,\"endsOn\":\"2026-12-04\",\"reason\":\"Network outage in week 11\"}" | jq --arg w $W '{version, window: (.windows[] | select(.id==$w) | {endsOn, originalEndsOn, state})}'
```

Expect `"endsOn": "2026-12-04"`, `"originalEndsOn": "2026-11-30"`, and the version one higher. Sending the old version again → 409 `conflict.stale_version`.

## 5. A Dean's override

The Dean of Science can change their own faculty's window, but not the institution's:

```bash
V=$(api $DAA localhost:8080/v1/academic-years/$Y | jq .version); WS=$(api $DAA localhost:8080/v1/academic-years/$Y | jq -r '.windows[] | select(.type=="ca_entry" and .facultyId!=null) | .id')
```

```bash
api $DEAN -X PATCH localhost:8080/v1/academic-years/$Y/windows/$WS -d "{\"version\":$V,\"endsOn\":\"2026-12-11\",\"reason\":\"Lab practicals\"}" | jq --arg w $WS '.windows[] | select(.id==$w) | {endsOn, state}'
```

```bash
api $DEAN -X PATCH localhost:8080/v1/academic-years/$Y/windows/$W -d "{\"version\":$((V+1)),\"endsOn\":\"2026-12-06\",\"reason\":\"x\"}" | jq '{status, code}'
```

Expect the override extended, then 403 on the institution's window.

## 6. Next year's draft, copied

```bash
N=$(api $DAA -X POST localhost:8080/v1/academic-years -d "{\"code\":\"2027/28\",\"startsOn\":\"2027-09-06\",\"copyFromYearId\":\"$Y\"}" | tee /dev/stderr | jq -r .id)
```

Expect 201, `"status": "draft"`, `"endsOn": "2028-08-04"`, and every semester, window and closure moved by 370 days. Then:
- The student doesn't see it: `api $STU localhost:8080/v1/academic-years/$N | jq .status` → 404.
- Public holidays have moved off their real dates (National Day on 2028-05-24): remove one and add it back on the right day:

```bash
NV=$(api $DAA localhost:8080/v1/academic-years/$N | jq .version); C=$(api $DAA localhost:8080/v1/academic-years/$N | jq -r '.closures[] | select(.nameEn=="National Day") | .id')
```

```bash
api $DAA -X DELETE "localhost:8080/v1/academic-years/$N/closures/$C?version=$NV" | jq .version
```

```bash
api $DAA -X POST localhost:8080/v1/academic-years/$N/closures -d "{\"version\":$((NV+1)),\"kind\":\"public_holiday\",\"nameEn\":\"National Day\",\"nameFr\":\"Fête nationale\",\"startsOn\":\"2028-05-20\",\"endsOn\":\"2028-05-20\"}" | jq '[.closures[] | .name+" "+.startsOn]'
```

- Publishing 2027/28 would make two published years. That's allowed (the next one is prepared while the current one runs), but this guide deletes the draft instead:

```bash
api $DAA -X DELETE "localhost:8080/v1/academic-years/$N?version=$((NV+2))" -o /dev/null -w '%{http_code}\n'
```

Expect `204`. Deleting the published 2026/27 → 409 `calendar.wrong_status`, and closing it before 31 July 2027 → 409 `calendar.year_not_over`.

## 7. Audit log and events

```bash
docker compose exec postgres psql -U postgres -d unisys -c "select action, reason, created_at from audit_log where entity_type = 'academic_year' order by created_at desc limit 10;"
```

```bash
docker compose exec postgres psql -U postgres -d unisys -c "select type, payload->>'reason' as reason, payload->>'newEndsOn' as new_end from outbox_events where type like 'foundation.Calendar%' order by created_at desc limit 5;"
```

Expect `calendar.window.update` rows with your reasons, and one `foundation.CalendarWindowChanged.v1` event for each window you extended.

## Reset

The seed only inserts what is missing, so the extensions stay. To put the seeded windows back:

```bash
docker compose exec postgres psql -U postgres -d unisys -c "update calendar_windows set ends_on = case when faculty_id is null then '2026-11-30'::date else '2026-12-07'::date end, original_ends_on = null where type = 'ca_entry'; update academic_years set version = 1 where code = '2026/27';"
```
