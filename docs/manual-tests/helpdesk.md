# Manual test: requests and helpdesk (M27)

Set up request categories, raise a request as a student (also from a blocked page's "Need help?"), and work it as the office: pick up, ask, resolve, reopen, confirm; reassign a late one and reroute one raised in the wrong category. The automated versions are `TestHelpdeskAPI` in `internal/server/itest/operations/helpdesk_test.go` and `TestWebRequests` in `internal/server/itest/web/operations_test.go`. Domain rules are covered by `internal/operations/helpdesk/helpdesk_test.go`.

## Endpoints

| Method | Path | Who | Result |
|---|---|---|---|
| `GET` | `/v1/me/help-categories` | Student | The active categories, in order |
| `GET`, `POST` | `/v1/me/help-requests` | Student | Their requests; raise one (201) |
| `GET` | `/v1/me/help-requests/{id}` | The student | The thread without internal notes, and what they may do |
| `POST` | `/v1/me/help-requests/{id}/reply`, `/reopen`, `/confirm`, `/withdraw` | The student | |
| `GET` | `/v1/help-requests?view=office\|mine\|waiting\|late\|resolved&categoryId=` | Staff who answer or head a category | Only the requests of their categories, at the student's faculty or department |
| `GET` | `/v1/help-requests/{id}` | Same | With the people it can be reassigned to and the categories to reroute to |
| `POST` | `/v1/help-requests/{id}/pick-up`, `/answer`, `/note`, `/resolve`, `/reroute` | Who answers the category | `answer` with `ask` pauses the target; with `resolve`, resolves |
| `POST` | `/v1/help-requests/{id}/reassign` | The head of the office (the category's head role) | To someone who answers the category for that student (`helpdesk.not_holder`) |
| `GET`, `POST`, `PATCH` | `/v1/help-categories[/{id}]`, `/archive`, `/restore` | System administrator | |

Rules:
- **A category** names the office, the role that answers (`handlerRole`), the role late requests go to (`headRole`), and the scope they are matched at: `institution` (any holder), `faculty` (holders at the student's faculty) or `department`. Target 1–60 days, reopen period 0–30 days. A `gate` (registration, fees, results, transcripts, records, hall) ties it to that page's "Need help?"; one active category per gate (`helpdesk.gate_taken`).
- **Statuses:** `open → in_progress → waiting ⇄ in_progress → resolved → closed`, or `withdrawn`. A resolved request reads as `closed` once the reopen period is over; reopening after that is `helpdesk.reopen_closed`.
- **The target** (BR-OPS-001) is the raise time plus the category's days. While the request waits on the student the clock is paused, and their answer moves the target on by the time waited. A request that is open or in progress past its target is **late**: it shows in the Late view of those who answer or head the category, and the head can reassign it.
- **Reroute** moves it to another category: open again, nobody holding it, with the new category's target counted from when it was raised. Staff who don't work the new category go back to their queue, which says it went to the other office.
- **A cap:** a student has at most 10 requests open, in progress or waiting at once; the 11th is `helpdesk.too_many_live` (409) until one is resolved or withdrawn.
- **Queues** are scoped in the query: another office's or faculty's backlog never hides your requests.
- **Internal notes** are never shown to the student.
- Every change is audited (`helpdesk.*`) and published (`operations.RequestChanged.v1` with the event, `operations.RequestCategoryChanged.v1`).

## 1. Tokens

As in [facilities.md](facilities.md) § 1 (run `go run ./cmd/devtool keycloak-sync` once), then:

```bash
SYS=$(tok sysadmin); OFF=$(tok officer); DEAN=$(tok dean_sc); REG=$(tok registrar); STU=$(tok student01)
```

## 2. The categories and the seeded request

```bash
api $SYS localhost:8080/v1/help-categories | jq '[.items[] | {nameEn, office, handlerRole, scope, targetDays, gate, open}]'
```

Expect Registration problems (faculty officer, faculty scope, gate registration), Fees and payments, Letters and attestations, Something broken on campus. student01 already has `HLP-2026-000001` open in Registration problems.

```bash
api $OFF localhost:8080/v1/help-requests | jq '[.items[] | {reference, subject, status, student: .student.matricule}]'
```

The Science faculty officer sees it. `registrar` doesn't (not their category): `api $REG localhost:8080/v1/help-requests | jq '.items | length'` is 0.

## 3. Work it

```bash
R=$(api $OFF localhost:8080/v1/help-requests | jq -r '.items[0].id'); api $OFF localhost:8080/v1/help-requests/$R/pick-up -d '{"version":1}' | jq '{status, owner}'
```

```bash
api $OFF localhost:8080/v1/help-requests/$R/note -d '{"version":2,"body":"Checked with the bursary"}' >/dev/null; api $OFF localhost:8080/v1/help-requests/$R/answer -d '{"version":3,"body":"Please send the slip number.","ask":true}' | jq '{status, targetAt}'
```

Expect `waiting`. As the student, the thread has no note; reply:

```bash
api $STU localhost:8080/v1/me/help-requests/$R | jq '{status, messages: [.messages[] | {kind, body, event}]}'
```

```bash
api $STU localhost:8080/v1/me/help-requests/$R/reply -d '{"version":4,"body":"Slip 0042"}' | jq '{status, targetAt}'
```

`in_progress`, with `targetAt` moved on by the time it waited. Resolve with a reply (`"resolve":true`), then as the student `/reopen` (with a body) or `/confirm`.

## 4. Late, reassigned, rerouted

Make it late in the database (`update helpdesk_requests set target_at = now() - interval '1 day' where reference = 'HLP-2026-000001'`, with `app.tenant_id` set), then:

```bash
api $DEAN "localhost:8080/v1/help-requests?view=late" | jq '[.items[] | {reference, late}]'
```

The Dean of Science reassigns it (`/reassign` with `ownerId` of `officer`); the officer can't. Rerouting to Letters and attestations (`/reroute` with its `categoryId`) puts it in the registrar's queue.

## 5. In the browser

As `student01` at `http://uba.localhost:8080`: **Requests → Help** lists the request; **New request** offers each category with its answer time. `/help/new?gate=registration&reason=hold.registration` picks Registration problems and says the office will see what blocked the student. A blocked registration page shows **Need help?** under each gate. In French the statuses read Envoyée, En traitement, Attend votre réponse.

As `officer`: the rail has **Requests**: Office queue, Mine, Waiting on student, Past target, Resolved, with a search and a Category filter. The request page has the student, where the request came from, the thread, and the reply box (Send · Send and ask · Send and resolve · Add internal note).

As `dean_sc`: Past target lists late ones, with **Reassign** (a dialog with the people who can take it).

As `sysadmin`: **Requests → Categories and targets**, with New category (drawer: name in both languages, office, answered by, matched at, late requests go to, target, reopen period, opens from) and Archive / Restore.
