# Manual test: facilities and venues (M26)

Keep the venue register, book a venue outside the timetable, approve requests, and follow a maintenance ticket from report to close. The automated versions are `TestFacilitiesAPI` in `internal/server/itest/operations/facilities_test.go` and `TestWebFacilities` in `internal/server/itest/web/operations_test.go`. Domain rules are covered by `internal/operations/facility/facility_test.go`.

## Endpoints

| Method | Path | Who | Result |
|---|---|---|---|
| `GET` | `/v1/venues?status=&campusId=` | Any member of staff | The register (in use and out of service unless `status` is given) |
| `POST` | `/v1/venues` | Facilities officer | 201; `facilities.code_taken` (409) for a code already used |
| `GET`, `PATCH` | `/v1/venues/{id}` | Staff; edit: Facilities officer | The venue with its bookings to come and open tickets |
| `POST` | `/v1/venues/{id}/out-of-service`, `/back-in-service`, `/archive` | Facilities officer | Archive is refused while bookings are to come (`facilities.has_bookings`) |
| `GET` | `/v1/venue-availability?start=&end=&people=` | Staff | Venues free for those times with enough seats |
| `GET` | `/v1/venue-bookings?tab=waiting\|upcoming\|past\|declined&mine=` | Staff (others' bookings: the office only) | |
| `POST` | `/v1/venue-bookings` | Staff | 201 `booked`, or `requested` when the venue needs approval |
| `POST` | `/v1/venue-bookings/{id}/approve`, `/refuse`, `/cancel` | Approve and refuse: the office. Cancel: the booker or the office | Approving refuses the requests it overlaps, with reason `overlap:<reference>` |
| `GET`, `POST` | `/v1/maintenance-tickets[?tab=open\|done\|closed]` | Staff report; the office sees all, others their own | |
| `POST` | `/v1/maintenance-tickets/{id}/assign`, `/start`, `/done`, `/close` | Facilities officer | `assign` can take the venue out of service |
| `POST` | `/v1/maintenance-tickets/{id}/reopen` | The reporter | "It isn't fixed": back to `reported` |
| `GET`, `POST` | `/v1/technicians`, `/v1/technicians/{id}/deactivate` | Facilities officer | |

Rules:
- **Who books straight away:** anyone, for a venue that doesn't need approval; the Facilities office always; staff of the owning unit when the venue says its staff book freely. Everyone else sends a request.
- **Clashes:** only `booked` bookings hold a venue. A new booking over one is refused (`facilities.clash`); requests may overlap each other, and approving one refuses the others.
- **Approving checks the venue again:** a request waiting while the venue went out of service is refused on approval (`facilities.not_bookable`), and so is one for more people than the venue now seats (`facilities.over_capacity`).
- **Who sees what:** the office sees every booking and ticket. Other staff see their own on the venue page and booking page; the requests an approval would refuse show to the office only.
- **Who books and reports:** every appointed staff role in the catalogue, at the scope it is held.
- **Bookings** start in the future, within a year, last at most 14 hours, and fit the seats (`facilities.over_capacity`). A started booking can't be cancelled (`facilities.started`). A booked booking reads as `used` once it has ended.
- **Out of service:** no new bookings; bookings already made stay. A ticket assigned with `outOfService` takes the venue out, and marking it done puts it back.
- **Tickets:** `reported → assigned → in_progress → done → closed`. A done ticket reads as closed 7 days after the fix unless the reporter reopens it first. Students report problems through Requests (category office `facilities`), not here.
- Every change is audited (`facilities.*`) and published (`operations.VenueChanged.v1`, `BookingChanged.v1`, `TicketChanged.v1`).

## 1. Start the stack and get tokens

```bash
make dev
```

The seed added a `facilities` login (Facilities officer) and lists `officer` at `uba`. Add them to the running Keycloak:

```bash
go run ./cmd/devtool keycloak-sync
```

```bash
tok() { curl -s -d grant_type=password -d client_id=unisys-dev -d username=$1 -d password=password http://localhost:8081/realms/uba/protocol/openid-connect/token | jq -r .access_token; }
```

```bash
FAC=$(tok facilities); REG=$(tok registrar); HOD=$(tok hod_csc); STU=$(tok student01)
```

```bash
api() { T=$1; shift; curl -s -H 'Host: uba.localhost' -H "Authorization: Bearer $T" -H 'Content-Type: application/json' "$@"; }
```

## 2. The register

```bash
api $REG localhost:8080/v1/venues | jq '[.items[] | {code, kind, seats, needsApproval, status}]'
```

Expect four venues: `AMPHI-A`, `ROOM-101`, `LAB-CS-1` (needs approval, owned by CS) and `HALL-CONF` (needs approval).

Adding one is the office's:

```bash
api $REG localhost:8080/v1/venues -d '{"code":"ROOM-102","nameEn":"Room 102","nameFr":"Salle 102","kind":"classroom","campusId":"'$(api $FAC localhost:8080/v1/venues | jq -r '.items[0].campusId')'","seats":50}' | jq .code
```

Expect `access.denied`. Repeat with `$FAC`: 201.

## 3. Book and approve

The seed has the registrar's Senate meeting waiting for the conference hall. The office's queue:

```bash
api $FAC "localhost:8080/v1/venue-bookings?tab=waiting" | jq '[.items[] | {reference, venue, purpose, overlaps}]'
```

Ask for an overlapping time as the HOD, then approve the Senate meeting:

```bash
B=$(api $FAC "localhost:8080/v1/venue-bookings?tab=waiting" | jq -r '.items[0]'); HALL=$(echo $B | jq -r .venueId); S=$(echo $B | jq -r .start); api $HOD localhost:8080/v1/venue-bookings -d '{"venueId":"'$HALL'","start":"'$S'","end":"'$(echo $B | jq -r .end)'","purpose":"CSC seminar","people":30}' | jq '{reference, status}'
```

```bash
api $FAC localhost:8080/v1/venue-bookings/$(echo $B | jq -r .id)/approve -d '{"version":1,"text":"Hall set for 60"}' | jq '{status, pushes: [.pushes[]?.reference]}'
```

Expect `booked`. The HOD's request is now `refused`, with a reason that names the Senate meeting's reference. The HOD books `LAB-CS-1` straight away, since CS owns it.

## 4. A maintenance ticket

```bash
T=$(api $FAC "localhost:8080/v1/maintenance-tickets" | jq -r '.items[0].id'); api $FAC localhost:8080/v1/maintenance-tickets/$T | jq '{problem, status, technicians: [.technicians[].name], affected, rights}'
```

Assign it with the venue out of service, then start, mark done, and check the venue:

```bash
TECH=$(api $FAC localhost:8080/v1/technicians | jq -r '.items[0].id'); api $FAC localhost:8080/v1/maintenance-tickets/$T/assign -d '{"version":1,"technicianId":"'$TECH'","priority":"urgent","outOfService":true}' | jq .status
```

The amphitheatre now reads `out_of_service`. After `/start` and `/done` (version 2, then 3) it is `in_use` again, and the ticket shows `closesAt` a week on. The reporter (`hod_csc`) can `/reopen` it until then.

## 5. In the browser

Sign in at `http://uba.localhost:8080` as `facilities`:

- The rail has **Facilities**. The register has tabs In use · Out of service · Archived, a search, Type and Campus filters, and **Add venue** (a drawer: the name in both languages, equipment, approval, owning unit).
- **Bookings** opens on Waiting. Open the Senate meeting: approve and refuse are dialogs, and the page lists the requests approving it would refuse.
- **Maintenance tickets** → the projector ticket → **Assign** (drawer): technicians by workload, priority, a note, "Take the venue out of service until it's fixed". Then Start, Mark fixed.
- **Technicians**: add one, deactivate one.

As `registrar`: the register has no Add venue. **New booking** asks when and for how many, then lists the free venues to choose from. As `superadmin` every page and action is there.
