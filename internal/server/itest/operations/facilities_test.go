//go:build integration

package operations

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/server"
	"unisys/internal/server/servertest"
	"unisys/internal/tenancy"
)

type caller = servertest.Caller

func want(t *testing.T, what string, code, got int, body map[string]any) {
	t.Helper()
	if got != code {
		t.Fatalf("%s: got %d, want %d: %v", what, got, code, body)
	}
}

func ver(b map[string]any) int { n, _ := b["version"].(float64); return int(n) }

func str(b map[string]any, k string) string { s, _ := b[k].(string); return s }

func items(b map[string]any) []map[string]any {
	var out []map[string]any
	for _, it := range b["items"].([]any) {
		out = append(out, it.(map[string]any))
	}
	return out
}

// count runs a count in the school.
func count(t *testing.T, a *server.App, slug, sql string, args ...any) int {
	t.Helper()
	var n int
	err := a.DB().ReadTx(tenancy.With(context.Background(), servertest.TenantBySlug(t, a, slug)), func(ctx context.Context) error {
		return servertest.QueryRow(ctx, sql, args...).Scan(&n)
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// at is a time days from now at hour:00 UTC, for bookings.
func at(days, hour int) time.Time {
	n := time.Now().UTC().AddDate(0, 0, days)
	return time.Date(n.Year(), n.Month(), n.Day(), hour, 0, 0, 0, time.UTC)
}

// M26 through the API: the Facilities officer keeps the register; any staff member books
// (straight away, or a request for a venue that needs approval); approving one request refuses
// the ones it overlaps, saying why; a booked slot can't be taken twice; a reported problem is
// assigned with the venue taken out of service, fixed (back in service), reopened by its
// reporter and closed; a student does none of it.
func TestFacilitiesAPI(t *testing.T) {
	a := servertest.Start(t)
	s := servertest.OperationsSchool(t, a)
	as := func(u string) caller { return servertest.As(t, a, s.Slug, u) }
	fac, reg, bursar, lect := as("fac"), as("registrar"), as("bursar"), as("lecturer")

	venue := map[string]any{"code": "HALL-CONF", "nameEn": "Conference hall", "nameFr": "Salle de conférence", "kind": "hall",
		"campusId": s.Campus.String(), "seats": 120, "equipment": []string{"projector", "pa"}, "needsApproval": true}
	st, b := reg.Do("POST", "/v1/venues", venue)
	want(t, "registrar adds a venue", 403, st, b)
	st, hall := fac.Do("POST", "/v1/venues", venue)
	want(t, "officer adds a venue", 201, st, hall)
	st, b = fac.Do("POST", "/v1/venues", venue)
	want(t, "same code", 409, st, b)
	if b["code"] != "facilities.code_taken" {
		t.Errorf("code %v", b["code"])
	}
	lab := servertest.Clone(venue)
	lab["code"], lab["kind"], lab["seats"], lab["needsApproval"], lab["ownerUnitId"], lab["ownerBooksFreely"] = "LAB-CS-1", "lab", 40, true, s.CS.String(), true
	st, labV := fac.Do("POST", "/v1/venues", lab)
	want(t, "lab owned by CS", 201, st, labV)
	if n := count(t, a, s.Slug, `select count(*) from outbox_events where type = 'operations.VenueChanged.v1'`); n != 2 {
		t.Errorf("VenueChanged events: %d", n)
	}
	if n := count(t, a, s.Slug, `select count(*) from audit_log where action = 'facilities.venue.add'`); n != 2 {
		t.Errorf("audit rows: %d", n)
	}

	// Two staff ask for overlapping times in the hall: both wait; the CS HOD books the CS lab straight away.
	hallID := str(hall, "id")
	book := func(c caller, venue string, from, to int, people int) (int, map[string]any) {
		return c.Do("POST", "/v1/venue-bookings", map[string]any{"venueId": venue, "start": at(3, from), "end": at(3, to),
			"purpose": "Make-up lecture", "people": people})
	}
	st, b = book(reg, hallID, 9, 11, 500)
	want(t, "over capacity", 422, st, b)
	st, r1 := book(reg, hallID, 9, 11, 80)
	want(t, "registrar asks", 201, st, r1)
	st, r2 := book(bursar, hallID, 10, 12, 60)
	want(t, "bursar asks", 201, st, r2)
	if r1["status"] != "requested" || r2["status"] != "requested" {
		t.Fatalf("statuses %v %v", r1["status"], r2["status"])
	}
	st, own := book(lect, str(labV, "id"), 9, 11, 30)
	want(t, "the owning department books its lab", 201, st, own)
	if own["status"] != "booked" {
		t.Errorf("owner unit books freely: %v", own["status"])
	}

	// The office's waiting tab; the registrar sees only their own.
	st, b = fac.Do("GET", "/v1/venue-bookings?tab=waiting", nil)
	want(t, "waiting", 200, st, b)
	if len(items(b)) != 2 || items(b)[0]["overlaps"].(float64) != 1 {
		t.Fatalf("waiting %v", b)
	}
	st, b = reg.Do("GET", "/v1/venue-bookings?tab=waiting", nil)
	want(t, "registrar's own", 200, st, b)
	if len(items(b)) != 1 {
		t.Errorf("registrar sees %d", len(items(b)))
	}
	st, b = reg.Do("POST", "/v1/venue-bookings/"+str(r1, "id")+"/approve", map[string]any{"version": ver(r1)})
	want(t, "registrar approves", 403, st, b)
	// Only the office sees the requests approving one would refuse: they are other people's.
	st, b = bursar.Do("GET", "/v1/venue-bookings/"+str(r2, "id"), nil)
	want(t, "bursar's own request", 200, st, b)
	if b["pushes"] != nil {
		t.Errorf("a booker sees other people's requests: %v", b["pushes"])
	}
	st, b = fac.Do("GET", "/v1/venue-bookings/"+str(r2, "id"), nil)
	want(t, "the office's view", 200, st, b)
	if ps, _ := b["pushes"].([]any); len(ps) != 1 {
		t.Errorf("office pushes: %v", b["pushes"])
	}

	// Approving r1 refuses r2, which says why.
	st, b = fac.Do("POST", "/v1/venue-bookings/"+str(r1, "id")+"/approve", map[string]any{"version": ver(r1), "text": "Hall set for 80"})
	want(t, "approve", 200, st, b)
	st, b = bursar.Do("GET", "/v1/venue-bookings/"+str(r2, "id"), nil)
	want(t, "refused request", 200, st, b)
	if b["status"] != "refused" || str(b, "reason") == "" {
		t.Errorf("r2 %v", b)
	}
	// The slot is taken now.
	st, b = book(bursar, hallID, 10, 11, 20)
	want(t, "the slot is booked", 409, st, b)
	if b["code"] != "facilities.clash" {
		t.Errorf("code %v", b["code"])
	}
	st, free := reg.Do("GET", "/v1/venue-availability?start="+at(3, 9).Format(time.RFC3339)+"&end="+at(3, 10).Format(time.RFC3339)+"&people=30", nil)
	want(t, "free venues", 200, st, free)
	for _, v := range items(free) {
		if v["id"] == hallID {
			t.Error("the booked hall is offered as free")
		}
	}

	// A request waiting while the hall goes out of service can't be approved then.
	st, r3 := reg.Do("POST", "/v1/venue-bookings", map[string]any{"venueId": hallID, "start": at(4, 9), "end": at(4, 10),
		"purpose": "Seminar", "people": 40})
	want(t, "registrar asks for day 4", 201, st, r3)

	// Maintenance: the registrar reports, the office assigns with the hall out of service.
	st, tech := fac.Do("POST", "/v1/technicians", map[string]any{"name": "Paul Ndi", "trade": "AV"})
	want(t, "technician", 201, st, tech)
	st, tk := reg.Do("POST", "/v1/maintenance-tickets", map[string]any{"venueId": hallID, "problem": "Projector won't turn on", "urgent": true})
	want(t, "report", 201, st, tk)
	if tk["priority"] != "urgent" || tk["status"] != "reported" {
		t.Errorf("ticket %v", tk)
	}
	st, b = as("stu1").Do("POST", "/v1/maintenance-tickets", map[string]any{"location": "Library", "problem": "Leak"})
	want(t, "students go through Requests", 403, st, b)
	tid := str(tk, "id")
	st, b = fac.Do("GET", "/v1/maintenance-tickets/"+tid, nil)
	want(t, "ticket for the office", 200, st, b)
	if b["affected"].(float64) < 1 || b["rights"].(map[string]any)["takeOut"] != true {
		t.Errorf("ticket detail %v", b)
	}
	st, tk = fac.Do("POST", "/v1/maintenance-tickets/"+tid+"/assign", map[string]any{"version": ver(tk), "technicianId": str(tech, "id"),
		"priority": "urgent", "outOfService": true})
	want(t, "assign", 200, st, tk)
	st, b = fac.Do("GET", "/v1/venues/"+hallID, nil)
	want(t, "hall", 200, st, b)
	if b["status"] != "out_of_service" {
		t.Errorf("hall out of service: %v", b["status"])
	}
	st, b = book(reg, hallID, 14, 15, 10)
	want(t, "booking an out-of-service venue", 409, st, b)
	st, b = fac.Do("POST", "/v1/venue-bookings/"+str(r3, "id")+"/approve", map[string]any{"version": ver(r3)})
	want(t, "approving for an out-of-service venue", 409, st, b)
	if b["code"] != "facilities.not_bookable" {
		t.Errorf("code %v", b["code"])
	}
	st, tk = fac.Do("POST", "/v1/maintenance-tickets/"+tid+"/start", map[string]any{"version": ver(tk)})
	want(t, "start", 200, st, tk)
	st, tk = fac.Do("POST", "/v1/maintenance-tickets/"+tid+"/done", map[string]any{"version": ver(tk)})
	want(t, "done", 200, st, tk)
	if tk["closesAt"] == nil {
		t.Error("a fixed ticket says when it closes")
	}
	st, b = fac.Do("GET", "/v1/venues/"+hallID, nil)
	want(t, "hall back", 200, st, b)
	if b["status"] != "in_use" {
		t.Errorf("hall back in service: %v", b["status"])
	}
	st, b = bursar.Do("POST", "/v1/maintenance-tickets/"+tid+"/reopen", map[string]any{"version": ver(tk)})
	want(t, "only the reporter reopens", 404, st, b)
	st, tk = reg.Do("POST", "/v1/maintenance-tickets/"+tid+"/reopen", map[string]any{"version": ver(tk), "reason": "Still flickers"})
	want(t, "reporter reopens", 200, st, tk)
	if tk["reopened"].(float64) != 1 {
		t.Errorf("reopened %v", tk)
	}
	if tk["status"] != "reported" {
		t.Errorf("a reopened ticket goes back to the office: %v", tk["status"])
	}
	st, tk = fac.Do("POST", "/v1/maintenance-tickets/"+tid+"/assign", map[string]any{"version": ver(tk), "technicianId": str(tech, "id"), "priority": "normal"})
	want(t, "assign again", 200, st, tk)
	st, tk = fac.Do("POST", "/v1/maintenance-tickets/"+tid+"/done", map[string]any{"version": ver(tk)})
	want(t, "done again", 200, st, tk)
	st, tk = fac.Do("POST", "/v1/maintenance-tickets/"+tid+"/close", map[string]any{"version": ver(tk)})
	want(t, "close", 200, st, tk)
	if tk["status"] != "closed" {
		t.Errorf("closed: %v", tk["status"])
	}

	// A fixed ticket reads as closed 7 days on.
	servertest.Owner(t, a, s.Slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, `insert into maintenance_tickets (id, tenant_id, reference, location, problem, priority, status, reported_by, reported_at,
			technician_id, assigned_at, done_at) values ($1, (select id from tenants where slug = $2), 'MNT-2026-999999', 'Gate', 'Lamp', 'normal', 'done', $3,
			now() - interval '9 days', $4, now() - interval '9 days', now() - interval '8 days')`, uuid.New(), s.Slug, servertest.SeedID(s.Slug, "user:registrar"),
			str(tech, "id"))
		return err
	})
	st, b = fac.Do("GET", "/v1/maintenance-tickets?tab=closed", nil)
	want(t, "closed tab", 200, st, b)
	found := false
	for _, it := range items(b) {
		if it["reference"] == "MNT-2026-999999" && it["status"] == "closed" {
			found = true
		}
	}
	if !found {
		t.Errorf("auto-closed ticket missing: %v", b)
	}

	// Archiving a venue with bookings to come is refused.
	st, hall = fac.Do("GET", "/v1/venues/"+hallID, nil)
	want(t, "hall again", 200, st, hall)
	st, b = fac.Do("POST", "/v1/venues/"+hallID+"/archive", map[string]any{"version": ver(hall)})
	want(t, "archive with bookings", 409, st, b)
}
