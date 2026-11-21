# Manual test: the Home dashboards (A-22 Paper P6-22, Student S02)

`/` is everyone's way into the web app. A student gets the student Home (Paper "S02 · Home", desktop and phone). Staff go on to `/home`, the staff Home (Paper "P6-22 · Home · Registrar / Dean FS / Lecturer"), which is built around their main role. It runs on the seeded school **University of Bamenda** (`uba`), whose 2026/27 calendar is published. The automated version is `TestWebHome` in `internal/server/web_home_integration_test.go`. The unit tests are in `web/admin/home_test.go`, `web/student/routes_test.go`, `web/dash/dash_test.go` and `TestDashboardKit` in `web/components`.

Every seeded login's password is `password`.

## Before you start

```bash
make dev
```

## Who lands where

| Sign in as | Open | Expect |
|---|---|---|
| (signed out) | `http://uba.localhost:8080/` | Keycloak's sign-in page, then back to `/` |
| `student01` | `/` | The student Home: top bar (Home · Courses · Fees · Results · Requests, EN/FR, the bell, your name and matricule) |
| `student01` | `/home` | Back to `/`: the staff Home isn't for students |
| `registrar` | `/` | On to `/home` |
| A user with no staff record and no role | `/home` | "Your account has no staff record or role yet" (403) |

## Staff Home (`/home`)

The page has the module rail only, with **Home** lit. There's no context panel.

| Part | Registrar · VC · system admin | Dean (`dean_sc`) | HOD (`hod_csc`) | Staff with no role (a lecturer) |
|---|---|---|---|---|
| Greeting | "Good morning/afternoon/evening, {first name}", today's date, then "First semester, week 12" | same | same | same |
| Sub line | "Registrar · Whole university · CA entry closes Mon" (the first deadline of the fortnight) | "Dean · Faculty of Science" | "Head of Department · Computer Science" | "Staff" |
| Glance band | **University at a glance**: students and the faculty and department counts | **Faculty of Science at a glance**: its students, departments, programmes | **Computer Science at a glance**: its programmes and courses | **My teaching at a glance** |
| Waiting on you | Head appointments to confirm (roles), faculties to approve (the VC), and "Appoint heads · n posts vacant" when you can appoint or propose | Head appointments in your faculty to confirm | "All caught up" | "All caught up" |
| Deadlines this fortnight | Institution windows that open or close within 14 days | Your faculty's windows (a Dean's override replaces the institution's) | Your faculty's windows | Institution windows |

Try:
- **Hide** on the glance band folds it away, and **Show** brings it back. This works without JavaScript.
- Figures whose module isn't built show "—" with "Comes with results (M15)", "payments (M18)", "course offerings (M10)", "marks entry (M13)" or "attendance (M11)". Nothing is invented.
- **Open Inbox**, **Audit log** and **Calendar** are greyed out (A-22 Inbox, the audit log page and the calendar page aren't built). Recent activity shows its "No activity to show yet" state.
- A task row goes to the faculty's page in Academics → Faculties & departments.
- `dean_sc` sees CA entry close on **7 Dec** (the Faculty of Science's override), so on 19 Nov it's outside the fortnight. The registrar sees the institution's **30 Nov**.

## Student Home (`/`)

| Sign in as | Expect |
|---|---|
| `student01` (paid instalment 1, no hold) | "Nothing needs you today." The next fee instalment with its days left, "Paid … of … XAF" and a green bar |
| `student40` (part-paid, registration hold) | A red **Registration hold** alert first. The summary reads "A hold is blocking registration". The instalment shows "Fee instalment · overdue" in red |
| `student50` (nothing paid, hold) | The same hold, and paid 0 |

Also check:
- Under the greeting: the programme code chip and "BSc Computer Science · Level 200".
- **Today's classes** shows the dashed "No classes to show yet" state (the M09 timetable isn't built). **Announcements** shows "No announcements yet" (M28).
- **First semester dates** lists the semester's start, every window in the order it finishes (your faculty's overrides included), then the semester's end. The next one coming is in blue.
- While course registration is open (1–30 Sep in the seed, so set a date in that range to see it), **To do** shows "Register your courses" with its closing date and the days left.
- **EN | FR** saves your language (`POST /me/language`) and reloads the page in French: "Bon après-midi", "Cours du jour", "jeu. 19 nov. 2026", "100 000 XAF". Switch back with **EN**.

## Phone width (375 px)

| Page | Expect |
|---|---|
| Staff Home | The rail becomes a scrolling bar at the top. The glance figures go two by two. The two columns stack, deadlines last. No sideways scroll |
| Student Home | A compact top bar (logo, bell, initials, Sign out). The sections move to a tab bar at the bottom, with Home lit. Headings turn into small caps labels. The columns stack: hold, classes, fee, dates, announcements |
