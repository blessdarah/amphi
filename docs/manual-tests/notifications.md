# Manual test: notifications and announcements (M28, S-26)

Events that affect a student become personal notifications, and offices send announcements to
students in their scope. Both land in one inbox, rendered in the reader's language (the
`Accept-Language` header, or the language set on `/v1/me`), and never carry a mark, a balance or a
health detail (BR-ACCESS-007). Only the in-app channel exists. The automated checks are in
`internal/server/itest/comms/notifications_test.go` and `internal/comms/notification/notification_test.go`.

## Set-up

Run `make migrate-up` (migration 00025), then restart the api **and the worker**: the worker runs
the subscribers that turn events into notifications. A worker built before this change marks
those events delivered without making notifications.

## What notifies a student

| Event | Notification | Opens |
|---|---|---|
| Matricule issued | `matricule_issued` | profile |
| Document reviewed | `document_accepted` / `document_rejected` | documents |
| Status changed | `status_changed` (critical) | profile |
| Record corrected | `record_corrected` | profile |
| Payment applied, receipt issued | `payment_confirmed` (critical) | receipt |
| Mobile money payment failed | `payment_failed` | payment |
| Bank slip rejected | `bank_slip_rejected` | bank slip |
| Hold lifted | `hold_lifted` | fees |
| Registered / add-drop change | `registered` / `registration_changed` | registration |
| Late or over-credit request decided | `late_approved`, `late_refused`, `over_credit_approved`, `over_credit_refused` | registration |

Try it: sign in as `student40` in `uba`, pay instalment 1 (`docs/manual-tests/payments.md`). Once
the worker has run, `GET /v1/me/inbox` shows *Payment confirmed* with the receipt number and a
link to the receipt, and *Hold lifted*.

## Inbox (anyone signed in; not tied to a module)

| Method | Path | Result |
|---|---|---|
| `GET` | `/v1/me/inbox?source=&unread=&before=&limit=` | Newest first; `source` is `personal` or an announcement audience; `next` is the cursor |
| `GET` | `/v1/me/inbox/unread-count` | The badge |
| `POST` | `/v1/me/inbox/{personal\|announcement}/{id}/read` | 204 |
| `POST` | `/v1/me/inbox/read-all` | 204 |
| `GET`, `PUT` | `/v1/me/notification-preferences` `{muted: [...]}` | Mute announcement sources; personal notifications and critical announcements always show |

## Announcements (M28)

| Method | Path | Who | Result |
|---|---|---|---|
| `POST` | `/v1/announcements` `{audience: {type, id, level}, titleEn, bodyEn, titleFr, bodyFr, critical}` | Registrar, VC, Director of Student Affairs (institution) · Dean (their faculty) · HOD (their department or its programmes) | 201 with `reach`; 403 outside the sender's scope |
| `GET` | `/v1/announcements` | Senders | What I sent, with `reach` and `reads` |
| `GET` | `/v1/announcements/{id}` | A student it reaches, or a sender in scope | One announcement |
| `POST` | `/v1/announcements/{id}/retract` `{version}` | A sender in scope | Gone from every inbox |

In `uba`: `hod_csc` can address the CSC department or BSc CS, `dean_sc` the Faculty of Science,
`registrar` everyone.

## Not built yet

- Push, SMS and email, the SMS fallback for critical notifications, quiet hours and delivery reports beyond reads.
- Registration-window reminders, hold placed (nothing places holds yet), results, timetable, exams and requests: their modules don't exist.
- Lecturer and class-delegate announcements (no offering or class audiences), and template editing by the system administrator.
