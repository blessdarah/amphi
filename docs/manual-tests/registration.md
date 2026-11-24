# Manual test: course registration (M07, A-15, A-17, S-10, S-11)

The HOD drafts the semester's offerings (course groups, lecturers, weekly slots, capacity) and the
Dean approves them. Students then register: the draft opens prefilled with their required courses,
they add electives, and submit, which is final. During add/drop they change courses. The Registrar,
Deans and HODs follow the window on a board, the Registrar lets a student register late, and the
HOD raises a student's credit maximum. The automated checks are in
`internal/server/itest/lifecycle/registration_test.go` and `internal/lifecycle/registration/registration_test.go`.

## Set-up

Run `make migrate-up` (migration 00024), then restart the api. In the `uba` seed, semester 1's
registration window (1 to 30 September) is over and semester 2's opens on 1 February. To test now,
sign in as `daa` and move semester 2's `course_registration` window to include today
(`PATCH /v1/academic-years/{yearId}/windows/{windowId}`), then add an `add_drop` window after it
(`POST /v1/academic-years/{yearId}/windows`).

Seeded students are level 200 on BSc CS v1: semester 2 has one core course, CSC202, owned by CSC.
Lecturers must be staff members; `GET /v1/staff` lists them.

## Offerings (A-15)

| Method | Path | Who | Result |
|---|---|---|---|
| `POST` | `/v1/semesters/{id}/offerings/start-from-curriculum` `{departmentId}` | HOD | A G1 draft of each of the department's courses that an approved curriculum puts in this semester |
| `POST` | `/v1/semesters/{id}/offerings` | HOD | 201 draft; `group` is unique per course and semester |
| `PUT` | `/v1/offerings/{id}` | HOD | Lecturers, slots (`{day, start, end}`), capacity; once approved only lecturers and capacity |
| `POST` | `/v1/semesters/{id}/offerings/submit` `{departmentId}` | HOD | All draft and returned offerings go to the Dean; 422 `offering.no_lecturer` if one has none |
| `POST` | `/v1/semesters/{id}/offerings/decision` `{departmentId, approve, comment}` | Dean | Approve all, or return all with a comment |
| `POST` | `/v1/offerings/{id}/withdraw` | HOD | Only when nobody is registered on it |
| `GET` | `/v1/offerings/{id}/class-list` | Its lecturers, HOD, Dean, Registrar | Registered students (drafts don't count) |

## Student (S-10, S-11)

| Method | Path | Result |
|---|---|---|
| `GET` | `/v1/me/registration` | Opens the draft while the window is open, prefilled and locked; `missingRequired` lists required courses with no approved offering; `eligibility` shows the gates |
| `GET` | `/v1/me/registration/snapshot` | Every offering I may take, with slots, seats left and the credit range |
| `POST` | `/v1/me/registrations/{id}/lines` `{offeringId, version}` | Adds a course; another group of a course already there switches it. 422 `registration.clash`, `registration.offering_full` |
| `DELETE` | `/v1/me/registrations/{id}/lines/{offeringId}?version=` | Removes an elective; 422 `registration.line_locked` for required courses |
| `POST` | `/v1/me/registrations/{id}/submit` `{version}` + `Idempotency-Key` | 200 registered with `REG-2026S2-000001`; 409 `gate.blocked` (window, enrolment, hold), 409 `registration.stale_version`, 422 credits out of range. The same key returns the same result |
| `POST` | `/v1/me/registrations/{id}/changes` `{add, drop, version}` + `Idempotency-Key` | Add/drop while that window is open; the whole set is checked again and the change is logged |
| `POST` | `/v1/me/registration/exceptions` `{kind: late \| over_credit, reason, credits}` | 201 pending |
| `GET` | `/v1/me/eligibility?action=registration.submit` | The gates in order: `window.closed`, `status.not_enrolled`, `hold.registration` |

Try `student40` (registration hold): the draft opens, and submit returns 409 with `hold.registration`.
Pay the instalment (`docs/manual-tests/payments.md`) and submit again.

## Window (A-17)

| Method | Path | Who | Result |
|---|---|---|---|
| `GET` | `/v1/semesters/{id}/registration/progress` | Registrar · Dean · HOD | Enrolled, registered, draft and not started per programme and level; pending exceptions |
| `GET` | `/v1/semesters/{id}/registration/not-registered?programmeId=&level=` | Registrar · Dean · HOD | Who hasn't registered, and the gates blocking each |
| `GET` | `/v1/semesters/{id}/registration/exceptions?kind=&status=` | Registrar · Dean · HOD | The queue |
| `POST` | `/v1/registration-exceptions/{id}/decision` `{version, approve, note, untilOn}` | Registrar (late, needs `untilOn`) · HOD (over-credit) | An approved over-credit request raises the maximum on the student's registration at once |

## Not built yet

- Prerequisites and carry-overs: the course bank has no prerequisites and there are no published results (M15).
- Timetabling (A-16): offerings carry their own weekly slots for clash checks until then.
- Lecturers accepting or flagging assignments, workload checks, copying last year's offerings, change requests after approval.
- Bursar fee-hold overrides, bulk reminders, and locking class lists when the window closes (a closed window already stops changes).
- Staff endpoints read the current academic year's semesters only.
